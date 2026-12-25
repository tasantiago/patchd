package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/evidence"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const (
	enrollTimeout     = 2 * time.Minute
	enrollHTTPTimeout = 30 * time.Second
	enrollMaxResponse = 1 << 20
	enrollMaxSkew     = 5 * time.Minute
)

// runEnroll registra a máquina no servidor e grava a credencial na pasta de dados.
// Aceita as mesmas opções do agente (-server, -data-dir...). O token de enrollment vem
// de um arquivo (-enroll-token-file ou PATCHD_ENROLL_TOKEN_FILE) ou do ambiente, nunca
// de flag: flags aparecem na lista de processos e no histórico do shell.
func runEnroll(args []string, look config.Lookup, stdout, stderr io.Writer, agentVersion string) int {
	cfg, err := loadAgentConfig(args, look, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var usageErr *config.UsageError
	if errors.As(err, &usageErr) {
		return exitConfig
	}
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.ServerURL == "" {
		fmt.Fprintln(stderr, "patchd-agent: informe o servidor (-server ou PATCHD_SERVER_URL)")
		return exitConfig
	}
	// Um container registrado viraria no servidor uma "máquina" que não existe.
	if why, refuse := containerCheck(allowContainer(look)); refuse {
		fmt.Fprintf(stderr, "patchd-agent: não registro um container como máquina (%s)\n", why)
		return exitConfig
	} else if why != "" {
		fmt.Fprintf(stderr, "patchd-agent: aviso: registrando de dentro de um container por PATCHD_ALLOW_CONTAINER=1 (só para desenvolvimento): %s\n", why)
	}
	token, err := enrollToken(cfg.EnrollTokenFile, look)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitConfig
	}

	// A mesma trava do install: dois registros simultâneos criariam duas máquinas.
	unlock, err := lockDataDir(cfg.DataDir, installLockWait, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitRuntime
	}
	defer unlock()

	// Já registrada: não registra de novo por engano (criaria outra máquina no servidor).
	if c, err := credential.Load(cfg.DataDir); err == nil {
		fmt.Fprintf(stderr, "patchd-agent: esta máquina já está registrada como %s (em %s); para registrar de novo, remova %s\n",
			c.MachineID, c.ServerURL, credential.Path(cfg.DataDir))
		return exitRuntime
	} else if !errors.Is(err, credential.ErrNotEnrolled) {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitRuntime
	}

	if err := setEnrollCA(cfg.CAFile); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitConfig
	}
	setEnrollRelay(cfg.Relay)
	c, err := enrollMachine(cfg.ServerURL, cfg.DataDir, token, agentVersion, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stderr, "patchd-agent: máquina registrada; credencial gravada em %s\n", credential.Path(cfg.DataDir))
	fmt.Fprintln(stdout, c.MachineID)
	return exitOK
}

// enrollMachine faz o registro: coleta as evidências, envia ao servidor e grava a
// credencial. Quem chama já conferiu que a máquina não está registrada e segura a trava.
func enrollMachine(serverURL, dataDir, token, agentVersion string, stderr io.Writer) (credential.Credential, error) {
	return enrollMachineContext(context.Background(), serverURL, dataDir, token, agentVersion, stderr)
}

func enrollMachineContext(parent context.Context, serverURL, dataDir, token, agentVersion string, stderr io.Writer) (credential.Credential, error) {
	// Antes do registro: sem isso, uma pasta sem permissão faria o servidor registrar a
	// máquina e consumir um uso do token, e a credencial emitida se perderia.
	if err := credential.CheckWritable(dataDir); err != nil {
		return credential.Credential{}, err
	}

	ctx, cancel := context.WithTimeout(parent, enrollTimeout)
	defer cancel()

	ev, problems := evidence.Collect(ctx, platform.ExecRunner{})
	for _, p := range problems {
		fmt.Fprintf(stderr, "patchd-agent: aviso: %s\n", p)
	}

	resp, err := postEnroll(ctx, serverURL, token, protocol.EnrollRequest{AgentVersion: agentVersion, Evidence: ev})
	if err != nil {
		return credential.Credential{}, fmt.Errorf("registro falhou: %w", err)
	}
	if skew := time.Since(resp.ServerTime); skew > enrollMaxSkew || skew < -enrollMaxSkew {
		fmt.Fprintf(stderr, "patchd-agent: aviso: o relógio desta máquina difere do servidor em %s\n", skew.Round(time.Second))
	}

	c := credential.Credential{
		MachineID:  resp.MachineID,
		Credential: resp.Credential,
		ServerURL:  serverURL,
		EnrolledAt: time.Now().UTC(),
	}
	if err := credential.Save(dataDir, c); err != nil {
		// O servidor já registrou a máquina; sem a credencial, ela vira um registro órfão.
		return c, fmt.Errorf("o servidor registrou a máquina %s, mas a credencial não foi gravada: %w", resp.MachineID, err)
	}
	if enrollRelay != "" {
		// O serviço sobe já sabendo do relé: fora da rede, o primeiro check-in passa por ele.
		if err := agent.SeedRelay(dataDir, enrollRelay); err != nil {
			fmt.Fprintf(stderr, "patchd-agent: aviso: guardar o relé no estado: %v (o serviço tenta o servidor direto até um check-in)\n", err)
		}
	}
	return c, nil
}

// enrollToken lê o token do arquivo (file: -enroll-token-file ou PATCHD_ENROLL_TOKEN_FILE,
// o preferido, porque o instalador pode apagá-lo logo depois) ou de PATCHD_ENROLL_TOKEN.
func enrollToken(file string, look config.Lookup) (string, error) {
	value, hasValue := look("PATCHD_ENROLL_TOKEN")
	switch {
	case file != "" && hasValue:
		return "", errors.New("informe o token por arquivo (-enroll-token-file ou PATCHD_ENROLL_TOKEN_FILE) ou por PATCHD_ENROLL_TOKEN, não pelos dois")
	case file != "":
		data, err := os.ReadFile(file)
		if err != nil {
			return "", fmt.Errorf("arquivo do token de enrollment: %w", err)
		}
		value = string(data)
	case !hasValue && ownSetup != nil: // o que veio no próprio instalador
		value = ownSetup.Token
	case !hasValue:
		return "", errors.New("token de enrollment ausente: use -enroll-token-file, PATCHD_ENROLL_TOKEN_FILE ou PATCHD_ENROLL_TOKEN")
	}
	value = strings.TrimSpace(value)
	if !strings.HasPrefix(value, identity.EnrollmentPrefix) {
		return "", fmt.Errorf("o token de enrollment deve começar com %s", identity.EnrollmentPrefix)
	}
	return value, nil
}

// enrollTransport é o transporte do registro: nil (as CAs do sistema) ou o do -ca-file
// (Aula 9.2), definido pelo enroll e pelo install antes de registrar.
var enrollTransport http.RoundTripper

// enrollRelay: o -relay do install e do enroll (docs/rele.md): sem resposta direta do
// servidor, o registro disca o relé; o TLS continua conferindo o nome do servidor.
var enrollRelay string

// setEnrollRelay aplica o -relay ao registro.
func setEnrollRelay(relay string) { enrollRelay = relay }

// setEnrollCA aplica o -ca-file ao registro.
func setEnrollCA(caFile string) error {
	rt, _, err := agentTransport(caFile)
	if err != nil {
		return err
	}
	enrollTransport = rt
	return nil
}

// postEnroll envia o pedido de registro e interpreta a resposta pelo código HTTP.
func postEnroll(ctx context.Context, serverURL, token string, req protocol.EnrollRequest) (protocol.EnrollResponse, error) {
	var out protocol.EnrollResponse
	body, err := json.Marshal(req)
	if err != nil {
		return out, err
	}
	url := strings.TrimRight(serverURL, "/") + "/api/v1/enroll"
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	requestID := newRequestID()
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Authorization", "Bearer "+token)
	hr.Header.Set("X-Request-ID", requestID)
	hr.Header.Set("User-Agent", "patchd-agent/"+req.AgentVersion)

	rt := enrollTransport
	if enrollRelay != "" {
		route := agent.NewRoute(nil)
		route.SetRelay(enrollRelay)
		rt = route.Wrap(rt)
		route.Choose(ctx, serverURL)
		if route.ViaRelay() {
			fmt.Fprintln(os.Stderr, "patchd-agent: o servidor não responde direto; registrando pelo relé", enrollRelay)
		}
	}
	resp, err := (&http.Client{Timeout: enrollHTTPTimeout, Transport: rt, CheckRedirect: agent.NoDowngrade}).Do(hr)
	if agent.ClosedWithoutResponse(err) {
		return out, &unreachableError{fmt.Errorf("%w: a conexão abriu, mas foi fechada sem resposta "+
			"(em geral, nada escutando atrás de uma porta publicada do Docker ou de um proxy)", err)}
	}
	if err != nil {
		var cert *tls.CertificateVerificationError
		if errors.As(err, &cert) { // tentar depois não conserta a CA nem o relógio
			return out, err
		}
		return out, &unreachableError{err}
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, enrollMaxResponse))
	if err != nil {
		return out, err
	}

	switch resp.StatusCode {
	case http.StatusCreated:
		if err := json.Unmarshal(data, &out); err != nil {
			return out, fmt.Errorf("resposta ilegível do servidor: %w", err)
		}
		if out.MachineID == "" || !strings.HasPrefix(out.Credential, identity.CredentialPrefix) {
			return out, errors.New("resposta do servidor sem ID ou credencial válidos")
		}
		return out, nil
	case http.StatusUnauthorized:
		return out, &refusedError{fmt.Errorf("o servidor recusou o token de enrollment (desconhecido, vencido, esgotado ou revogado; "+
			"o token pelo relé só vale fora da rede, e o comum só dentro; o motivo está no log do servidor, request_id %s)", requestID)}
	default:
		var e protocol.ErrorResponse
		_ = json.Unmarshal(data, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = strings.TrimSpace(string(data))
		}
		err := fmt.Errorf("o servidor respondeu %d: %s (request_id %s)", resp.StatusCode, msg, requestID)
		switch resp.StatusCode {
		case http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout: // quem respondeu foi o proxy
			return out, &unreachableError{err}
		}
		return out, err
	}
}

// unreachableError: o servidor não respondeu. O token e a CA podem estar certos.
type unreachableError struct{ error }

func (e *unreachableError) Unwrap() error { return e.error }

// refusedError: o servidor recusou o token. Com ele, tentar de novo não adianta.
type refusedError struct{ error }

func (e *refusedError) Unwrap() error { return e.error }

// newRequestID gera o X-Request-ID: o mesmo valor aparece no log do servidor.
func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
