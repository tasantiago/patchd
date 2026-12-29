// Package agent é o laço de check-in do patchd-agent (Aula 4.4): fala com o servidor
// usando a credencial do enrollment, decide o que enviar, guarda o que não pôde ser
// enviado e escolhe quando tentar de novo.
package agent

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/telaremota"
)

const (
	httpTimeout     = 2 * time.Minute // um inventário grande numa rede lenta
	maxResponseSize = 1 << 20
)

// ErrUnauthorized: o servidor recusou a credencial (revogada, banco restaurado, servidor
// errado). Repetir não adianta: alguém precisa registrar a máquina de novo.
var ErrUnauthorized = errors.New("o servidor recusou a credencial da máquina")

// RejectedError: o servidor recusou o conteúdo (4xx que não é 401). Repetir o mesmo envio
// não adianta; o próximo ciclo coleta de novo.
type RejectedError struct {
	Status    int
	Code      string
	Message   string
	RequestID string
}

func (e *RejectedError) Error() string {
	return fmt.Sprintf("o servidor recusou o envio: %d %s: %s (request_id %s)", e.Status, e.Code, e.Message, e.RequestID)
}

// TransientError: rede fora, servidor fora ou sobrecarregado (5xx, 408, 429). Vale tentar
// de novo, com espera crescente.
type TransientError struct {
	Err       error
	RequestID string
	// Code é o código de erro do servidor, quando ele mandou um (ex.: "selfservice_off"
	// no 503 do autoatendimento, Aula 17.3).
	Code string
}

func (e *TransientError) Error() string {
	return fmt.Sprintf("%v (request_id %s)", e.Err, e.RequestID)
}

func (e *TransientError) Unwrap() error { return e.Err }

// Temporary: é o que jobs.Transient procura para responder "adiado" em vez de "falhou".
func (e *TransientError) Temporary() bool { return true }

// Client envia os relatórios com a credencial da máquina, sempre comprimidos em gzip.
type Client struct {
	BaseURL      string
	Credential   string
	AgentVersion string
	HTTP         *http.Client
	// Capabilities vão em cada check-in (Aula 8.1): o servidor só entrega jobs a quem
	// anuncia que sabe recebê-los.
	Capabilities []string
	// Late: as que dependem de um programa do computador, conferidas a cada check-in.
	Late []LateCapability

	// Injetáveis nos testes do download.
	downloadIdle, retryWait time.Duration
}

// LateCapability é o que o agente só faz com um programa do computador, que pode chegar ou sair depois da partida: no Linux, a janela das
// perguntas é a do zenity, e quem o instala é o próprio painel.
type LateCapability struct {
	Name  string
	Ready func() bool
}

// announced: as capacidades de agora.
func (c *Client) announced() []string {
	out := slices.Clone(c.Capabilities)
	for _, l := range c.Late {
		if l.Ready() {
			out = append(out, l.Name)
		}
	}
	return out
}

// NewClient monta o cliente com o prazo padrão.
// NoDowngrade: o redirecionamento de https para http é recusado. O cliente do Go repassa o
// Authorization (a credencial da máquina, o token de registro) a um redirecionamento para o
// mesmo host, inclusive trocando https por http: um proxy reverso que redirecione para http
// faria a credencial de cada máquina passar em texto claro. De http para https, segue.
func NoDowngrade(req *http.Request, via []*http.Request) error {
	if len(via) > 0 && via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
		return fmt.Errorf("o servidor redirecionou de https para http (%s): recusado, a credencial iria sem criptografia", req.URL.Redacted())
	}
	if len(via) >= 10 {
		return errors.New("mais de 10 redirecionamentos")
	}
	return nil
}

func NewClient(baseURL, credential, agentVersion string) *Client {
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		Credential:   credential,
		AgentVersion: agentVersion,
		HTTP:         &http.Client{Timeout: httpTimeout, CheckRedirect: NoDowngrade},
		Capabilities: []string{protocol.CapabilityJobs},
	}
}

// post envia v como JSON comprimido para path e decodifica a resposta 2xx em out.
func (c *Client) post(ctx context.Context, path string, v, out any) (string, error) {
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if err := json.NewEncoder(zw).Encode(v); err != nil {
		return "", err
	}
	if err := zw.Close(); err != nil {
		return "", err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, &buf)
	if err != nil {
		return "", err
	}
	requestID := newRequestID()
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Authorization", "Bearer "+c.Credential)
	req.Header.Set("X-Request-ID", requestID)
	req.Header.Set("User-Agent", "patchd-agent/"+c.AgentVersion)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return requestID, ctx.Err() // encerramento do agente: não é falha do servidor
		}
		if ClosedWithoutResponse(err) {
			err = fmt.Errorf("%w: a conexão abriu, mas foi fechada sem resposta", err)
		}
		return requestID, &TransientError{Err: err, RequestID: requestID}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	if err != nil {
		return requestID, &TransientError{Err: err, RequestID: requestID}
	}

	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		if err := json.Unmarshal(data, out); err != nil {
			return requestID, &TransientError{Err: fmt.Errorf("resposta ilegível: %w", err), RequestID: requestID}
		}
		return requestID, nil
	case resp.StatusCode == http.StatusUnauthorized:
		return requestID, ErrUnauthorized
	case resp.StatusCode >= 500, resp.StatusCode == http.StatusRequestTimeout, resp.StatusCode == http.StatusTooManyRequests:
		var e protocol.ErrorResponse
		_ = json.Unmarshal(data, &e)
		return requestID, &TransientError{Err: fmt.Errorf("o servidor respondeu %d", resp.StatusCode), RequestID: requestID, Code: e.Error.Code}
	default:
		var e protocol.ErrorResponse
		_ = json.Unmarshal(data, &e)
		return requestID, &RejectedError{Status: resp.StatusCode, Code: e.Error.Code, Message: e.Error.Message, RequestID: requestID}
	}
}

// CheckIn faz o contato periódico e diz se o servidor já tem o inventário com esse hash.
// state (pode ser nil) é a rede e os discos de agora (Aula 12.1).
func (c *Client) CheckIn(ctx context.Context, inventoryHash string, state *protocol.MachineState) (protocol.CheckinResponse, error) {
	return c.CheckInWith(ctx, inventoryHash, state, nil, "")
}

// CheckInWith é o check-in com as amostras de desempenho e o motivo do check-in antecipado
// (docs/monitoramento.md).
func (c *Client) CheckInWith(ctx context.Context, inventoryHash string, state *protocol.MachineState, perf []protocol.PerfSample,
	reason string) (protocol.CheckinResponse, error) {
	return c.CheckInFull(ctx, inventoryHash, state, perf, reason, nil)
}

// CheckInFull é o check-in com os jobs adiados cujo programa fechou ("tentar assim que fechar").
func (c *Client) CheckInFull(ctx context.Context, inventoryHash string, state *protocol.MachineState, perf []protocol.PerfSample,
	reason string, unblocked []int64) (protocol.CheckinResponse, error) {
	var out protocol.CheckinResponse
	_, err := c.post(ctx, "/api/v1/agent/checkin", protocol.CheckinRequest{
		AgentVersion: c.AgentVersion, InventoryHash: inventoryHash, SentAt: time.Now().UTC(), Capabilities: c.announced(),
		State: state, Perf: perf, Reason: reason, Unblocked: unblocked,
	}, &out)
	return out, err
}

// SendJobResult envia o resultado (ou a recusa) de um job.
func (c *Client) SendJobResult(ctx context.Context, id int64, res protocol.JobResult) (protocol.SubmitResponse, error) {
	var out protocol.SubmitResponse
	_, err := c.post(ctx, fmt.Sprintf("%s%d/result", protocol.JobResultPath, id), res, &out)
	return out, err
}

// SendDiskKey entrega à guarda a chave de recuperação do disco, já fechada (docs/filevault.md). Sem erro: o servidor a tem.
func (c *Client) SendDiskKey(ctx context.Context, k protocol.DiskKey) error {
	var out protocol.SubmitResponse
	_, err := c.post(ctx, protocol.DiskKeyPath, k, &out)
	return err
}

// Screen manda o estado (e o quadro, se houver) de uma sessão da Tela remota e devolve as
// entradas. O quadro vai como veio (JPEG não ganha nada com gzip). 404: a sessão acabou do
// lado do servidor (telaremota.ErrSessionGone).
func (c *Client) Screen(ctx context.Context, session string, up telaremota.Upload) (protocol.ScreenReply, error) {
	var out protocol.ScreenReply
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+protocol.ScreenPath+session, bytes.NewReader(up.JPEG))
	if err != nil {
		return out, err
	}
	requestID := newRequestID()
	req.Header.Set("Authorization", "Bearer "+c.Credential)
	req.Header.Set("X-Request-ID", requestID)
	req.Header.Set("User-Agent", "patchd-agent/"+c.AgentVersion)
	req.Header.Set(protocol.ScreenHeaderState, up.State)
	if up.Detail != "" {
		req.Header.Set(protocol.ScreenHeaderDetail, strings.ToValidUTF8(strings.Map(func(r rune) rune {
			if r < 0x20 || r == 0x7f {
				return ' '
			}
			return r
		}, up.Detail), ""))
	}
	if up.JPEG != nil {
		req.Header.Set("Content-Type", "image/jpeg")
		req.Header.Set(protocol.ScreenHeaderFrame, protocol.ScreenSize(up.W, up.H))
		req.Header.Set(protocol.ScreenHeaderSize, protocol.ScreenSize(up.ScreenW, up.ScreenH))
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return out, ctx.Err()
		}
		return out, &TransientError{Err: err, RequestID: requestID}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseSize))
	switch {
	case err != nil:
		return out, &TransientError{Err: err, RequestID: requestID}
	case resp.StatusCode == http.StatusNotFound:
		return out, telaremota.ErrSessionGone
	case resp.StatusCode == http.StatusUnauthorized:
		return out, ErrUnauthorized
	case resp.StatusCode != http.StatusOK:
		return out, &RejectedError{Status: resp.StatusCode, Message: strings.TrimSpace(string(data)), RequestID: requestID}
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return out, &TransientError{Err: fmt.Errorf("resposta ilegível: %w", err), RequestID: requestID}
	}
	return out, nil
}

// SendInventory envia o inventário.
func (c *Client) SendInventory(ctx context.Context, rep protocol.InventoryReport) (protocol.SubmitResponse, error) {
	var out protocol.SubmitResponse
	_, err := c.post(ctx, "/api/v1/agent/inventory", rep, &out)
	return out, err
}

// SendScan envia a busca de atualizações.
func (c *Client) SendScan(ctx context.Context, rep protocol.PatchScanReport) (protocol.SubmitResponse, error) {
	var out protocol.SubmitResponse
	_, err := c.post(ctx, "/api/v1/agent/scan", rep, &out)
	return out, err
}

// SelfServiceCatalog pede a loja do usuário nesta máquina (Aula 17.3). Quem é o usuário
// vem do token de quem abriu o canal local; o servidor confere a máquina pela credencial.
func (c *Client) SelfServiceCatalog(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceCatalog, error) {
	var out protocol.SelfServiceCatalog
	_, err := c.post(ctx, protocol.SelfServiceCatalogPath, u, &out)
	return out, err
}

// Shield pede a "Minha Proteção" do usuário nesta máquina (docs/shield.md).
func (c *Client) Shield(ctx context.Context, u protocol.SelfServiceUser) (protocol.ShieldView, error) {
	var out protocol.ShieldView
	_, err := c.post(ctx, protocol.ShieldPath, u, &out)
	return out, err
}

// SelfServiceRequest manda o pedido do usuário; o servidor refaz a loja e decide.
func (c *Client) SelfServiceRequest(ctx context.Context, r protocol.SelfServiceRequest) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceRequestPath, r, &out)
	return out, err
}

// SelfServiceSuggest manda a sugestão de programa do usuário.
func (c *Client) SelfServiceSuggest(ctx context.Context, sug protocol.SelfServiceSuggestion) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceSuggestPath, sug, &out)
	return out, err
}

// SelfServiceHelp manda o pedido de ajuda do usuário.
func (c *Client) SelfServiceHelp(ctx context.Context, h protocol.SelfServiceHelp) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceHelpPath, h, &out)
	return out, err
}

// SelfServiceHelpFix pede uma das correções que a TI liberou para quem usa o computador.
func (c *Client) SelfServiceHelpFix(ctx context.Context, h protocol.SelfServiceHelpFix) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceHelpFixPath, h, &out)
	return out, err
}

// SelfServiceHelpPhoto manda a foto da tela num pedido de ajuda do usuário.
func (c *Client) SelfServiceHelpPhoto(ctx context.Context, h protocol.SelfServiceHelpPhoto) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceHelpPhotoPath, h, &out)
	return out, err
}

// SelfServicePrinters lê as impressoras, as de perto desta máquina primeiro.
func (c *Client) SelfServicePrinters(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServicePrinters, error) {
	var out protocol.SelfServicePrinters
	_, err := c.post(ctx, protocol.SelfServicePrintersPath, u, &out)
	return out, err
}

// SelfServiceGuides lê os guias "Como fazer".
func (c *Client) SelfServiceGuides(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceGuides, error) {
	var out protocol.SelfServiceGuides
	_, err := c.post(ctx, protocol.SelfServiceGuidesPath, u, &out)
	return out, err
}

// SelfServiceChanges lê o que mudou neste computador.
func (c *Client) SelfServiceChanges(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceChanges, error) {
	var out protocol.SelfServiceChanges
	_, err := c.post(ctx, protocol.SelfServiceChangesPath, u, &out)
	return out, err
}

// SelfServiceGuideVote diz se o guia ajudou.
func (c *Client) SelfServiceGuideVote(ctx context.Context, v protocol.SelfServiceGuideVote) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceGuideVotePath, v, &out)
	return out, err
}

// SelfServiceNotices lê os avisos da TI que valem agora para esta máquina.
func (c *Client) SelfServiceNotices(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceNotices, error) {
	var out protocol.SelfServiceNotices
	_, err := c.post(ctx, protocol.SelfServiceNoticesPath, u, &out)
	return out, err
}

// SelfServiceHelpReply manda a resposta do usuário no pedido de ajuda dele.
func (c *Client) SelfServiceHelpReply(ctx context.Context, h protocol.SelfServiceHelpReply) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceHelpReplyPath, h, &out)
	return out, err
}

// SelfServiceHelpClose encerra o pedido de ajuda do próprio usuário.
func (c *Client) SelfServiceHelpClose(ctx context.Context, h protocol.SelfServiceHelpClose) (protocol.SelfServiceResponse, error) {
	var out protocol.SelfServiceResponse
	_, err := c.post(ctx, protocol.SelfServiceHelpClosePath, h, &out)
	return out, err
}

// SelfServiceLogo baixa o logotipo do painel (Aula 19.1b), até limit bytes. Quem chama confere
// o SHA-256 e a imagem.
func (c *Client) SelfServiceLogo(ctx context.Context, limit int64) ([]byte, error) {
	var b bytes.Buffer
	if _, err := c.Download(ctx, protocol.SelfServiceLogoPath, &b, limit); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// newRequestID gera o X-Request-ID: o mesmo valor aparece no log do servidor.
func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// SendRecovery conta o que quem vigia o agente viu neste computador (docs/recuperacao.md).
func (c *Client) SendRecovery(ctx context.Context, r protocol.RecoveryReport) error {
	var out protocol.SubmitResponse
	_, err := c.post(ctx, protocol.RecoveryPath, r, &out)
	return err
}
