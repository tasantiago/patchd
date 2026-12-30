// Package localapi é o canal local do autoatendimento (Aula 17.3): o app do usuário (17.4),
// ou o "patchd-agent selfservice" na linha de comando, fala com o agente da própria máquina
// por um named pipe, e o agente fala com o servidor com a credencial da máquina.
//
// Quem pediu não é algo que o app diz: o agente lê a conta e os grupos do token do Windows
// de quem abriu o pipe. O app só escolhe o que pedir; um app adulterado consegue, no máximo,
// pedir em nome do próprio usuário o que a loja dele já oferece.
package localapi

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/ui"
)

// PipeName é o nome do canal. Um nome fixo: o app não precisa de configuração.
const PipeName = `\\.\pipe\patchd-autoatendimento`

// Operações do canal.
const (
	OpWhoami                = "whoami"  // quem o agente vê: conta e grupos do token
	OpCatalog               = "catalog" // a loja do usuário nesta máquina
	OpRequest               = "request" // pedir atualizar ou instalar
	OpLogo                  = "logo"    // Aula 19.1b: o logotipo do painel, para a Central
	OpStandardization       = "standardization"
	OpStandardizationReport = "standardization_report"
	OpShield                = "shield"      // Atende+ Shield: a "Minha Proteção" (docs/shield.md)
	OpSuggest               = "suggest"     // sugerir à TI um programa que não está na loja
	OpHelp                  = "help"        // pedir ajuda à TI
	OpHelpClose             = "help_close"  // "já resolveu"
	OpHelpFix               = "help_fix"    // "tente resolver agora": uma correção que a TI liberou
	OpHelpPhoto             = "help_photo"  // a foto da tela que a pessoa escolheu mandar
	OpPrinters              = "printers"    // as impressoras que a TI cadastrou
	OpPrinterAdd            = "printer_add" // no Linux: o agente põe uma delas no computador (ID)
	OpGuides                = "guides"      // os guias "Como fazer" que a TI escreveu
	OpGuideVote             = "guide_vote"  // o guia ajudou (Action "sim") ou não ("nao")
	OpChanges               = "changes"     // o que mudou neste computador
	OpNotices               = "notices"     // os avisos da TI que valem agora
	OpMyComputer            = "my_computer" // o que está para atrapalhar quem usa este computador
	OpNetwork               = "network"     // a rede e o servidor, vistos pelo agente agora
	OpPresenting            = "presenting"  // a pessoa está com uma apresentação em tela cheia
	OpHelpReply             = "help_reply"  // a resposta de quem pediu, ou "não resolveu"
	OpMacUpdate             = "mac_update"  // a atualização do macOS que a TI encomendou (docs/macos.md)
	OpTalkCall              = "talk_call"   // há um técnico querendo conversar com esta pessoa? (docs/conversa.md)
	OpTalk                  = "talk"        // a conversa: ID, Action (protocol.TalkRead...) e, ao dizer, Detail
)

// O que se faz no OpMacUpdate, além de ler (Action vazia).
const (
	MacRemind = "lembrete" // o ícone pergunta se está na hora de lembrar a pessoa
	MacLater  = "depois"   // a pessoa pede para lembrar mais tarde (At)
)

// Códigos de erro do canal (Response.Code).
const (
	CodeInvalid     = "invalido"     // pedido malformado
	CodeIdentity    = "identidade"   // não foi possível saber quem chamou, ou não é usuário interativo
	CodeLimit       = "limite"       // pedidos demais deste usuário
	CodeBusy        = "ocupado"      // conexões demais ao mesmo tempo
	CodeOff         = "desligado"    // o autoatendimento está desligado no servidor
	CodeUnavailable = "indisponivel" // o servidor não respondeu
	CodeServer      = "servidor"     // o servidor recusou (credencial, versão etc.)
	CodeNoTalk      = "sem_conversa" // a conversa não existe mais, ou não é desta conta
	CodePrinter     = "impressora"   // o agente não conseguiu adicionar a impressora; Error diz por quê
)

// MaxRequestSize: o pedido é uma linha de JSON; mais que isso é recusado. Só a foto da tela passa
// de maxPlainRequest (a imagem vai em base64, um terço maior).
const (
	MaxRequestSize  = protocol.MaxHelpPhoto*4/3 + maxPlainRequest
	maxPlainRequest = 64 << 10
)

// Request é o que o app manda: uma linha de JSON por conexão.
type Request struct {
	StandardizationResult *protocol.StandardizationResult `json:"standardization_result,omitempty"`
	Op                    string                          `json:"op"`
	App                   string                          `json:"app,omitempty"`
	Action                string                          `json:"action,omitempty"`
	// At (Aula 17.6): no "reiniciar", a hora escolhida; vazio: agora.
	At *time.Time `json:"at,omitempty"`
	// Close: "Fechar o programa e instalar" (atualizar e instalar).
	Close bool `json:"close,omitempty"`
	// Name e Detail: no "suggest", o nome do programa e para que o usuário precisa.
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
	// No "help": Name é o assunto, Detail o que está acontecendo, Contact como falar com a
	// pessoa. No "help_close": ID, o pedido.
	Contact string `json:"contact,omitempty"`
	ID      int64  `json:"id,omitempty"`
	// JPEG: no "help_photo", a imagem já reduzida; ID é o pedido.
	JPEG []byte `json:"jpeg,omitempty"`
}

// Response é a resposta do agente: uma linha de JSON, e a conexão termina.
type Response struct {
	Standardization *protocol.StandardizationPlan `json:"standardization,omitempty"`
	OK              bool                          `json:"ok"`
	Code            string                        `json:"code,omitempty"`
	Error           string                        `json:"error,omitempty"`
	Account         string                        `json:"account,omitempty"`
	// DisplayName: o nome de exibição da conta (o do AD), para a Central mostrar "Fulano de
	// Tal (DOMINIO\usuario)". Vazio: sem nome (ou agente anterior).
	DisplayName string                        `json:"display_name,omitempty"`
	Groups      []string                      `json:"groups,omitempty"` // só no whoami
	Catalog     *protocol.SelfServiceCatalog  `json:"catalog,omitempty"`
	Result      *protocol.SelfServiceResponse `json:"result,omitempty"`
	// Shield: no "shield", a "Minha Proteção" (nil: o servidor não tem o Shield).
	Shield *protocol.ShieldView `json:"shield,omitempty"`
	// Notices: no "notices", os avisos da TI.
	Notices []protocol.SelfServiceNotice `json:"notices,omitempty"`
	// Printers: no "printers".
	Printers []protocol.SelfServicePrinter `json:"printers,omitempty"`
	// Guides: no "guides".
	Guides []protocol.SelfServiceGuide `json:"guides,omitempty"`
	// Changes: no "changes".
	Changes *protocol.SelfServiceChanges `json:"changes,omitempty"`
	// MyComputer: no "my_computer". Só o que é de quem chamou, e do computador.
	MyComputer *protocol.MyComputer `json:"my_computer,omitempty"`
	// Network: no "network".
	Network *protocol.MyNetwork `json:"network,omitempty"`
	// MyMac: no "mac_update" (nil: não há atualização para esta pessoa).
	MyMac *protocol.MyMac `json:"my_mac,omitempty"`
	// TalkCall: no "talk_call" (nil: ninguém quer conversar). Talk: no "talk".
	TalkCall *protocol.TalkCall `json:"talk_call,omitempty"`
	Talk     *protocol.TalkView `json:"talk,omitempty"`
	// TalkAsk: no "talk_call", a pergunta que o sistema faz agora a quem está na tela (nil: nenhuma).
	TalkAsk *protocol.TalkAsk `json:"talk_ask,omitempty"`
	// Aula 19.1b: no "logo", a imagem já conferida pelo agente (vazia: nenhuma).
	Logo     []byte `json:"logo,omitempty"`
	LogoType string `json:"logo_type,omitempty"`
}

// Identity é quem abriu o pipe, como o token do Windows diz.
type Identity struct {
	Account    string   // DOMINIO\usuario
	Groups     []string // DOMINIO\grupo, sem os desligados e os "só para negar"
	Unresolved int      // grupos cujo nome não foi resolvido (ficaram de fora)
	SID        string   // o SID do usuário (Windows); vazio fora dele
}

// SIDs que decidem quem pode usar o canal.
const (
	sidInteractive    = "S-1-5-4" // INTERATIVO: logon no console ou por área de trabalho remota
	sidLocalSystem    = "S-1-5-18"
	sidLocalService   = "S-1-5-19"
	sidNetworkService = "S-1-5-20"
)

// Atributos dos grupos no token (winnt.h).
const (
	groupEnabled   = 0x00000004
	groupDenyOnly  = 0x00000010
	groupIntegrity = 0x00000020
	groupLogonID   = 0xC0000000
)

// TokenGroup é um grupo do token: o SID, os atributos e o nome (vazio se não resolvido).
type TokenGroup struct {
	SID   string
	Attrs uint32
	Name  string
}

// TokenInfo é o que o lado do Windows leu do token, já com os nomes.
type TokenInfo struct {
	UserSID string
	Account string // DOMINIO\usuario; vazio se o nome não foi resolvido
	Groups  []TokenGroup
}

// KeepGroup diz se o grupo conta para a loja: ligado, e não "só para negar" (o grupo
// Administradores de quem está com o UAC fica assim), nem o SID da sessão, nem o nível de
// integridade. O lado do Windows só resolve o nome dos que passam aqui.
func KeepGroup(attrs uint32) bool {
	return attrs&groupEnabled != 0 && attrs&groupDenyOnly == 0 && attrs&groupIntegrity == 0 && attrs&groupLogonID != groupLogonID
}

// IdentityFrom decide se quem chamou pode usar o canal e monta a identidade.
func IdentityFrom(t TokenInfo) (Identity, error) {
	switch t.UserSID {
	case sidLocalSystem, sidLocalService, sidNetworkService:
		return Identity{}, errors.New("conta de serviço: o autoatendimento é para o usuário da sessão")
	}
	interactive := slices.ContainsFunc(t.Groups, func(g TokenGroup) bool {
		return g.SID == sidInteractive && KeepGroup(g.Attrs)
	})
	if !interactive {
		return Identity{}, errors.New("não é uma sessão interativa (console ou área de trabalho remota)")
	}
	if t.Account == "" {
		return Identity{}, errors.New("o nome da conta não foi resolvido")
	}
	id := Identity{Account: t.Account}
	if strings.HasPrefix(t.UserSID, "S-1-") {
		id.SID = t.UserSID
	}
	seen := map[string]bool{}
	for _, g := range t.Groups {
		if !KeepGroup(g.Attrs) || g.SID == sidInteractive { // INTERATIVO todos têm: não conta
			continue
		}
		if !protocol.ValidSelfServiceGroup(g.Name) {
			// Sem nome, ou um nome que o servidor recusaria (longo demais): fica de fora,
			// em vez de a identidade inteira ser recusada (os grupos só liberam ofertas).
			id.Unresolved++
			continue
		}
		k := strings.ToLower(g.Name)
		if seen[k] {
			continue
		}
		seen[k] = true
		id.Groups = append(id.Groups, g.Name)
	}
	slices.SortFunc(id.Groups, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	if len(id.Groups) > protocol.MaxSelfServiceGroups {
		id.Groups = id.Groups[:protocol.MaxSelfServiceGroups]
	}
	return id, nil
}

// Conn é uma conexão do pipe: lê e escreve com prazo, e diz quem está do outro lado.
// Identify só funciona depois de o pedido ter sido lido (exigência do Windows).
type Conn interface {
	io.Reader
	io.Writer
	SetDeadline(t time.Time) error
	Identify() (TokenInfo, error)
	Close() error
}

// Backend é o servidor, pela credencial da máquina (o *agent.Client).
type Backend interface {
	SelfServiceCatalog(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceCatalog, error)
	SelfServiceRequest(ctx context.Context, r protocol.SelfServiceRequest) (protocol.SelfServiceResponse, error)
}

// ShieldBackend é o caminho da "Minha Proteção" (o agente; agentes de teste podem não ter).
type ShieldBackend interface {
	Shield(ctx context.Context, u protocol.SelfServiceUser) (protocol.ShieldView, error)
}

type StandardizationBackend interface {
	Standardization(context.Context, protocol.SelfServiceUser) (protocol.StandardizationPlan, error)
	StandardizationReport(context.Context, protocol.SelfServiceUser, protocol.StandardizationResult) error
}

// SuggestBackend é o caminho da sugestão de programa (o agente; agentes de teste podem não ter).
type SuggestBackend interface {
	SelfServiceSuggest(ctx context.Context, sug protocol.SelfServiceSuggestion) (protocol.SelfServiceResponse, error)
}

// NoticesBackend lê os avisos da TI.
type NoticesBackend interface {
	SelfServiceNotices(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceNotices, error)
}

// PrintersBackend é o caminho das impressoras.
type PrintersBackend interface {
	SelfServicePrinters(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServicePrinters, error)
}

// GuidesBackend é o caminho dos guias "Como fazer".
type GuidesBackend interface {
	SelfServiceGuides(ctx context.Context, u protocol.SelfServiceUser) (protocol.SelfServiceGuides, error)
	SelfServiceGuideVote(ctx context.Context, v protocol.SelfServiceGuideVote) (protocol.SelfServiceResponse, error)
}

// HelpBackend é o caminho do pedido de ajuda.
type HelpBackend interface {
	SelfServiceHelp(ctx context.Context, h protocol.SelfServiceHelp) (protocol.SelfServiceResponse, error)
	SelfServiceHelpClose(ctx context.Context, h protocol.SelfServiceHelpClose) (protocol.SelfServiceResponse, error)
	SelfServiceHelpReply(ctx context.Context, h protocol.SelfServiceHelpReply) (protocol.SelfServiceResponse, error)
	SelfServiceHelpFix(ctx context.Context, h protocol.SelfServiceHelpFix) (protocol.SelfServiceResponse, error)
	SelfServiceHelpPhoto(ctx context.Context, h protocol.SelfServiceHelpPhoto) (protocol.SelfServiceResponse, error)
}

// LogoBackend (Aula 19.1b): o servidor que entrega o logotipo do painel. Opcional: um
// Backend sem ele deixa a Central com o ícone padrão.
type LogoBackend interface {
	SelfServiceLogo(ctx context.Context, limit int64) ([]byte, error)
}

// logoRetry: depois de uma falha, o mesmo logotipo só é tentado de novo depois disso.
const logoRetry = 10 * time.Minute

// Limites do canal, por usuário (a conta, sem diferenciar maiúsculas).
const (
	RequestLimit  = 5 // pedidos (atualizar, instalar)...
	RequestWindow = 10 * time.Minute
	QueryLimit    = 60 // consultas (loja, whoami)...
	QueryWindow   = 10 * time.Minute
	MaxConns      = 4 // conexões atendidas ao mesmo tempo, de todos os usuários

	readTimeout    = 10 * time.Second
	backendTimeout = time.Minute
	writeTimeout   = 10 * time.Second
	drainTimeout   = 2 * time.Second

	rebootStatusTimeout = 20 * time.Second
)

// Server atende o canal. OnCreated é chamado quando um pedido vira job (ou, desde a 18.4,
// quando a loja mostra um job do usuário ainda não entregue, como o de um pedido que a TI
// acabou de aprovar): o agente faz o check-in na hora em vez de esperar a próxima hora.
type Server struct {
	// DisplayName: o nome de exibição da conta (hoststate.DisplayName). nil: sem nome.
	DisplayName func(account string) string
	// MyComputer: o retrato do computador para a própria pessoa (internal/mycomputer). nil: não há.
	MyComputer func(ctx context.Context, account string) protocol.MyComputer
	// Network: a rede lida na hora, para "Resolver um problema". nil: não há.
	Network func(ctx context.Context) protocol.MyNetwork
	// AddPrinter põe uma impressora da lista da TI neste computador (internal/cups). nil: quem adiciona é a própria Central, ou ninguém.
	AddPrinter func(ctx context.Context, p protocol.SelfServicePrinter) error
	// OS: o sistema deste computador; vazio, o do executável. Os testes o trocam.
	OS string
	// Presenting: a Central diz que há uma apresentação em tela cheia (docs/nao-atrapalhar.md): os
	// jobs de campanha esperam, com limite. nil: o agente não usa.
	Presenting func()
	// MyMac: a atualização do macOS para quem chamou (internal/macupdate). nil: não é um Mac.
	MyMac MyMac
	// AtScreen: a sessão desta conta está na tela (e não desconectada). nil: vale qualquer sessão.
	AtScreen  func(ctx context.Context, account string) bool
	Backend   Backend
	Logger    *slog.Logger
	OnCreated func()
	// RebootStatus (Aula 17.6): o reinício pendente lido na hora; a loja do servidor traz o
	// da última busca, que pode ter um dia. nil: fica o do servidor.
	RebootStatus func(ctx context.Context) (protocol.RebootStatus, error)
	// OnAppName (Aula 20.10): o nome da Central que o servidor mandou na loja (já conferido).
	// O agente grava na cópia da Central; chamado em outra goroutine, a cada consulta.
	OnAppName func(name string)

	now  func() time.Time
	once sync.Once
	sem  chan struct{}
	mu   sync.Mutex
	hits map[string][]time.Time

	logoMu    sync.Mutex
	logoSHA   string // o que está guardado; vazio: nenhum
	logoType  string
	logoData  []byte
	logoFail  string // o SHA-256 que falhou por último, e quando
	logoFailT time.Time
}

// MyMac responde à pessoa sobre a atualização do Mac dela.
type MyMac interface {
	Mine(ctx context.Context, account string) *protocol.MyMac
	Remind(ctx context.Context, account string) bool
	Later(at time.Time) bool
}

func (s *Server) init() {
	s.once.Do(func() {
		if s.now == nil {
			s.now = time.Now
		}
		s.sem = make(chan struct{}, MaxConns)
		s.hits = map[string][]time.Time{}
	})
}

// HandleConn lê um pedido, identifica quem chamou, atende e responde. Fecha a conexão.
func (s *Server) HandleConn(ctx context.Context, c Conn) {
	s.init()
	defer c.Close()

	_ = c.SetDeadline(s.now().Add(readTimeout))
	req, err := readRequest(c)
	var resp Response
	switch {
	case err != nil:
		resp = fail(CodeInvalid, "pedido ilegível: "+err.Error())
	default:
		select {
		case s.sem <- struct{}{}:
			// Quem está do outro lado é um usuário comum: um pedido que causasse um pânico não pode derrubar o
			// serviço (SYSTEM) nem ficar com a vaga.
			resp = fail(CodeUnavailable, "o agente não conseguiu atender; tente de novo em instantes")
			safego.Do(s.Logger, "pedido da Central", func() { resp = s.identified(ctx, c, req) })
			<-s.sem
		default:
			resp = fail(CodeBusy, "o agente está atendendo outros pedidos; tente de novo em instantes")
		}
	}

	_ = c.SetDeadline(s.now().Add(writeTimeout))
	b, _ := json.Marshal(resp)
	if _, err := c.Write(append(b, '\n')); err != nil {
		s.Logger.Debug("autoatendimento: resposta não entregue", "error", err)
		return
	}
	// Espera o app fechar a ponta dele: fechar antes pode descartar a resposta que ainda
	// está no buffer do pipe.
	_ = c.SetDeadline(s.now().Add(drainTimeout))
	_, _ = io.Copy(io.Discard, io.LimitReader(c, MaxRequestSize))
}

func (s *Server) identified(ctx context.Context, c Conn, req Request) Response {
	tok, err := c.Identify()
	if err != nil {
		s.Logger.Warn("autoatendimento: quem chamou não foi identificado", "error", err)
		return fail(CodeIdentity, "não foi possível identificar o usuário")
	}
	id, err := IdentityFrom(tok)
	if err != nil {
		s.Logger.Warn("autoatendimento: chamada recusada", "motivo", err.Error())
		return fail(CodeIdentity, err.Error())
	}
	if id.Unresolved > 0 {
		s.Logger.Debug("autoatendimento: grupos sem nome resolvido ficaram de fora", "quantos", id.Unresolved)
	}
	ctx, cancel := context.WithTimeout(ctx, backendTimeout)
	defer cancel()
	return s.Serve(ctx, id, req)
}

// displayName: o nome de exibição da conta, se o servidor sabe achar.
func (s *Server) displayName(account string) string {
	if s.DisplayName == nil {
		return ""
	}
	return s.DisplayName(account)
}

// Serve atende um pedido de quem já foi identificado.
func (s *Server) Serve(ctx context.Context, id Identity, req Request) Response {
	s.init()
	u := protocol.SelfServiceUser{Account: id.Account, Groups: id.Groups, SID: id.SID}
	if u.Groups == nil {
		u.Groups = []string{}
	}
	switch req.Op {
	case OpStandardization, OpStandardizationReport:
		if wait, ok := s.allow("standardization:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		backend, ok := s.Backend.(StandardizationBackend)
		if !ok {
			return fail(CodeOff, "Padronização indisponível neste agente.")
		}
		if req.Op == OpStandardization {
			plan, err := backend.Standardization(ctx, u)
			if err != nil {
				return s.backendError("padronização", err)
			}
			if err := plan.Check(); err != nil {
				return fail(CodeServer, "Plano de padronização inválido.")
			}
			return Response{OK: true, Account: id.Account, Standardization: &plan}
		}
		if req.StandardizationResult == nil {
			return fail(CodeInvalid, "Resultado ausente.")
		}
		if err := req.StandardizationResult.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
		if err := backend.StandardizationReport(ctx, u, *req.StandardizationResult); err != nil {
			return s.backendError("relatar padronização", err)
		}
		return Response{OK: true, Account: id.Account}
	case OpWhoami, OpCatalog:
		if wait, ok := s.allow("q:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		if req.Op == OpWhoami {
			return Response{OK: true, Account: id.Account, Groups: u.Groups, DisplayName: s.displayName(id.Account)}
		}
		cat, err := s.Backend.SelfServiceCatalog(ctx, u)
		if err != nil {
			return s.backendError("loja", err)
		}
		// Aula 18.4: um job deste usuário que ainda não chegou à máquina (a TI aprovou o pedido
		// agora há pouco): o check-in vem já, em vez de na próxima hora.
		if s.OnCreated != nil && undelivered(cat, s.now()) {
			s.OnCreated()
		}
		if cat.Reboot != nil && s.RebootStatus != nil {
			rctx, cancel := context.WithTimeout(ctx, rebootStatusTimeout)
			st, err := s.RebootStatus(rctx)
			cancel()
			if err == nil && st.Pending != nil {
				liveReboot(cat.Reboot, st)
			}
		}
		cat.Logo = s.syncLogo(ctx, cat.Logo)
		if cat.AppName != "" && protocol.CheckAppName(cat.AppName) != nil {
			s.Logger.Warn("autoatendimento: nome da Central recusado", "error", protocol.CheckAppName(cat.AppName))
			cat.AppName = ""
		}
		if cat.AppName != "" && s.OnAppName != nil {
			go s.OnAppName(cat.AppName)
		}
		return Response{OK: true, Account: id.Account, Catalog: &cat, DisplayName: s.displayName(id.Account)}
	case OpShield:
		if wait, ok := s.allow("shield:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		backend, ok := s.Backend.(ShieldBackend)
		if !ok {
			return fail(CodeOff, "Shield indisponível neste agente.")
		}
		v, err := backend.Shield(ctx, u)
		if err != nil {
			return s.backendError("shield", err)
		}
		if err := v.Check(); err != nil {
			return fail(CodeServer, "Resposta do Shield inválida.")
		}
		return Response{OK: true, Account: id.Account, Shield: &v, DisplayName: s.displayName(id.Account)}
	case OpLogo:
		if wait, ok := s.allow("q:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		s.logoMu.Lock()
		defer s.logoMu.Unlock()
		return Response{OK: true, Account: id.Account, Logo: s.logoData, LogoType: s.logoType}
	case OpRequest:
		if err := checkRequest(req); err != nil {
			return fail(CodeInvalid, err.Error())
		}
		if wait, ok := s.allow("r:"+id.Account, RequestLimit, RequestWindow); !ok {
			s.Logger.Warn("autoatendimento: limite de pedidos", "account", id.Account, "app", req.App)
			return limited(wait)
		}
		res, err := s.Backend.SelfServiceRequest(ctx, protocol.SelfServiceRequest{SelfServiceUser: u, App: req.App, Action: req.Action, RebootAt: req.At, Close: req.Close})
		if err != nil {
			return s.backendError("pedido", err)
		}
		s.Logger.Info("autoatendimento: pedido", "account", id.Account, "app", req.App, "acao", req.Action,
			"status", res.Status, "job_id", res.JobID)
		if res.Status == protocol.SelfServiceCreated && s.OnCreated != nil {
			s.OnCreated()
		}
		return Response{OK: true, Account: id.Account, Result: &res}
	case OpSuggest:
		backend, ok := s.Backend.(SuggestBackend)
		if !ok {
			return fail(CodeOff, "Sugestões indisponíveis neste agente.")
		}
		sug := protocol.SelfServiceSuggestion{SelfServiceUser: u}
		sug.Name, sug.Detail = protocol.CleanSuggestion(req.Name, req.Detail)
		if err := sug.Check(); err != nil {
			return fail(CodeInvalid, err.Error())
		}
		if wait, ok := s.allow("s:"+id.Account, RequestLimit, RequestWindow); !ok {
			s.Logger.Warn("autoatendimento: limite de sugestões", "account", id.Account)
			return limited(wait)
		}
		res, err := backend.SelfServiceSuggest(ctx, sug)
		var re *agent.RejectedError
		if errors.As(err, &re) && re.Status == http.StatusNotFound {
			return fail(CodeServer, "o servidor ainda não recebe sugestões de programa; avise o suporte")
		}
		if errors.As(err, &re) && re.Code == "invalid_suggestion" {
			return fail(CodeInvalid, re.Message)
		}
		if err != nil {
			return s.backendError("sugestão", err)
		}
		s.Logger.Info("autoatendimento: sugestão", "account", id.Account, "status", res.Status, "sugestao", res.SuggestionID)
		return Response{OK: true, Account: id.Account, Result: &res}
	case OpNotices:
		if wait, ok := s.allow("n:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		backend, ok := s.Backend.(NoticesBackend)
		if !ok {
			return fail(CodeOff, "Avisos indisponíveis neste agente.")
		}
		l, err := backend.SelfServiceNotices(ctx, u)
		var re *agent.RejectedError
		if errors.As(err, &re) && re.Status == http.StatusNotFound {
			return fail(CodeOff, "O servidor ainda não manda avisos.")
		}
		if err != nil {
			return s.backendError("avisos", err)
		}
		return Response{OK: true, Account: id.Account, Notices: l.Notices}
	case OpPrinters:
		return s.printers(ctx, id, u)
	case OpPrinterAdd:
		return s.printerAdd(ctx, id, u, req.ID)
	case OpGuides, OpGuideVote:
		return s.guides(ctx, id, u, req)
	case OpChanges:
		return s.changes(ctx, id, u)
	case OpMyComputer:
		if wait, ok := s.allow("q:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		if s.MyComputer == nil {
			return fail(CodeOff, "Meu computador indisponível neste agente.")
		}
		m := s.MyComputer(ctx, id.Account)
		return Response{OK: true, Account: id.Account, MyComputer: &m}
	case OpNetwork: // um limite próprio: conferir o computador não gasta as consultas da pessoa
		if wait, ok := s.allow("net:"+id.Account, QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		if s.Network == nil {
			return fail(CodeOff, "A leitura da rede não existe neste agente.")
		}
		n := s.Network(ctx)
		return Response{OK: true, Account: id.Account, Network: &n}
	case OpPresenting:
		// Um limite próprio (uma por minuto, com folga): não gasta o das consultas da pessoa.
		if wait, ok := s.allow("p:"+id.Account, 2*QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		if s.Presenting == nil {
			return fail(CodeOff, "Este agente não espera apresentação.")
		}
		s.Presenting()
		return Response{OK: true, Account: id.Account}
	case OpMacUpdate: // só lê o próprio Mac; o servidor não entra nisto
		if wait, ok := s.allow("mac:"+id.Account, 2*QueryLimit, QueryWindow); !ok {
			return limited(wait)
		}
		if s.MyMac == nil {
			return fail(CodeOff, "Este computador não é um Mac.")
		}
		if req.Action == MacLater && (req.At == nil || !s.MyMac.Later(*req.At)) {
			return fail(CodeInvalid, "Não deu para adiar o lembrete para essa hora.")
		}
		m := s.MyMac.Mine(ctx, id.Account)
		if m != nil && req.Action == MacRemind {
			m.Remind = s.MyMac.Remind(ctx, id.Account)
		}
		return Response{OK: true, Account: id.Account, MyMac: m}
	case OpTalkCall, OpTalk:
		return s.talk(ctx, id, req)
	case OpHelp, OpHelpClose, OpHelpReply, OpHelpFix, OpHelpPhoto:
		return s.help(ctx, id, u, req)
	default:
		return fail(CodeInvalid, fmt.Sprintf("operação desconhecida %q", req.Op))
	}
}

// syncLogo deixa guardado o logotipo que o servidor anuncia (want: o SHA-256) e devolve o
// SHA-256 do que está guardado, para a Central só pedir o que o agente tem. A imagem é
// conferida aqui (SHA-256, PNG ou JPEG de verdade, tamanho e pixels): o app recebe pelo
// canal só o que passou.
func (s *Server) syncLogo(ctx context.Context, want string) string {
	s.logoMu.Lock()
	defer s.logoMu.Unlock()
	lb, ok := s.Backend.(LogoBackend)
	switch {
	case want == "" || !ok:
		s.logoSHA, s.logoType, s.logoData = "", "", nil
		return ""
	case want == s.logoSHA:
		return want
	case want == s.logoFail && s.now().Sub(s.logoFailT) < logoRetry:
		return s.logoSHA
	}
	lctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	b, err := lb.SelfServiceLogo(lctx, ui.MaxLogoSize)
	if err == nil {
		sum := sha256.Sum256(b)
		if got := hex.EncodeToString(sum[:]); got != want {
			err = fmt.Errorf("SHA-256 diferente do anunciado (%s…)", got[:12])
		}
	}
	var ct string
	if err == nil {
		ct, _, _, err = ui.CheckLogo(b)
	}
	if err != nil {
		s.Logger.Warn("autoatendimento: logotipo do painel não usado", "error", err)
		s.logoFail, s.logoFailT = want, s.now()
		return s.logoSHA
	}
	s.logoSHA, s.logoType, s.logoData = want, ct, b
	return want
}

// undelivered: há job do usuário pendente (criado, não entregue), de até um dia atrás.
func undelivered(cat protocol.SelfServiceCatalog, now time.Time) bool {
	for _, j := range cat.Requests {
		if j.ID > 0 && j.State == "pendente" && now.Sub(j.CreatedAt) < 24*time.Hour {
			return true
		}
	}
	return false
}

var appID = regexp.MustCompile(`^[a-z0-9][a-z0-9._+-]{0,63}$`)

func checkRequest(r Request) error {
	switch r.Action {
	case protocol.SelfServiceReboot: // Aula 17.6: o reinício é do computador, sem programa
		if r.App != "" || r.Close {
			return errors.New("o reiniciar não leva programa")
		}
		return nil
	case protocol.SelfServiceWindows, protocol.SelfServiceOS: // as atualizações do sistema: do computador, sem programa nem hora
		if r.App != "" || r.Close || r.At != nil {
			return errors.New("as atualizações do sistema não levam programa nem hora")
		}
		return nil
	case protocol.SelfServiceUpdate, protocol.SelfServiceInstall:
		if r.At != nil {
			return errors.New("hora só no reiniciar")
		}
	default:
		return fmt.Errorf("ação inválida: use %s, %s, %s, %s ou %s", protocol.SelfServiceUpdate, protocol.SelfServiceInstall, protocol.SelfServiceReboot, protocol.SelfServiceWindows, protocol.SelfServiceOS)
	}
	if !appID.MatchString(r.App) {
		return errors.New("programa inválido")
	}
	return nil
}

// allow conta uma chamada na janela do usuário; ok=false com a espera até a próxima vaga.
func (s *Server) allow(key string, limit int, window time.Duration) (time.Duration, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key = strings.ToLower(key)
	now := s.now()
	keep := func(ts []time.Time) []time.Time {
		return slices.DeleteFunc(ts, func(t time.Time) bool { return now.Sub(t) >= window })
	}
	if len(s.hits) > 1000 { // muitos usuários: limpa os que já saíram da janela
		for k, ts := range s.hits {
			if ts = keep(ts); len(ts) == 0 {
				delete(s.hits, k)
			} else {
				s.hits[k] = ts
			}
		}
	}
	ts := keep(s.hits[key])
	if len(ts) >= limit {
		s.hits[key] = ts
		return ts[0].Add(window).Sub(now), false
	}
	s.hits[key] = append(ts, now)
	return 0, true
}

func limited(wait time.Duration) Response {
	min := int((wait + time.Minute - 1) / time.Minute)
	return fail(CodeLimit, fmt.Sprintf("pedidos demais em pouco tempo; tente de novo em %d minuto(s)", min))
}

// liveReboot troca o pendente da última busca pelo lido agora, com os motivos de agora. Se a
// máquina reiniciou depois da busca, o que foi instalado antes já valeu e sai da lista.
func liveReboot(rb *protocol.SelfServiceRebootState, st protocol.RebootStatus) {
	rb.Pending = st.Pending
	rb.Reasons = nil
	if *st.Pending {
		rb.Reasons = protocol.RebootReasons(st)
	}
	if st.LastBoot == nil {
		return
	}
	if rb.LastBoot == nil || st.LastBoot.After(*rb.LastBoot) {
		kept := rb.Updates[:0]
		for _, u := range rb.Updates {
			if u.Date != nil && u.Date.After(*st.LastBoot) {
				kept = append(kept, u)
			}
		}
		rb.Updates = kept
	}
	lb := *st.LastBoot
	rb.LastBoot = &lb
}

// backendError traduz a falha com o servidor para o usuário; o detalhe fica no log.
func (s *Server) backendError(what string, err error) Response {
	var te *agent.TransientError
	var re *agent.RejectedError
	switch {
	case errors.As(err, &te) && te.Code == "selfservice_off":
		return fail(CodeOff, "o autoatendimento está desligado no servidor")
	case errors.Is(err, agent.ErrUnauthorized):
		s.Logger.Error("autoatendimento: o servidor recusou a credencial da máquina", "op", what)
		return fail(CodeServer, "o servidor não reconheceu esta máquina; avise o suporte")
	case errors.As(err, &re):
		s.Logger.Warn("autoatendimento: o servidor recusou", "op", what, "error", err)
		return fail(CodeServer, "o servidor recusou o pedido ("+re.Code+")")
	default:
		s.Logger.Warn("autoatendimento: servidor indisponível", "op", what, "error", err)
		return fail(CodeUnavailable, "o servidor não respondeu; tente de novo em alguns minutos")
	}
}

func fail(code, msg string) Response { return Response{Code: code, Error: msg} }

// readRequest lê uma linha de JSON, até MaxRequestSize.
func readRequest(r io.Reader) (Request, error) {
	line, err := bufio.NewReader(io.LimitReader(r, MaxRequestSize+1)).ReadBytes('\n')
	if len(line) > MaxRequestSize {
		return Request{}, errors.New("grande demais")
	}
	if err != nil && !(errors.Is(err, io.EOF) && len(line) > 0) {
		return Request{}, err
	}
	var req Request
	dec := json.NewDecoder(strings.NewReader(string(line)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		return Request{}, errors.New("JSON inválido")
	}
	if len(line) > maxPlainRequest && req.Op != OpHelpPhoto {
		return Request{}, errors.New("grande demais")
	}
	return req, nil
}
