package descoberta

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/masterzen/winrm"
	"github.com/masterzen/winrm/soap"

	"github.com/tasantiago/patchd/internal/credential"
)

func TestWindowsInstallRejectsInvalidPayload(t *testing.T) {
	for _, in := range []WindowsInstall{
		{IP: "192.0.2.1", Username: "conta", Password: "senha"},                       // sem instalador
		{IP: "localhost", Username: "conta", Password: "senha", Package: []byte("x")}, // só IP: o nome poderia levar a outro lugar
		{IP: "2001:db8::1", Username: "conta", Password: "senha", Package: []byte("x")},
		{IP: "192.0.2.1", Username: "conta", Package: []byte("x")},
	} {
		if err := InstallWindows(context.Background(), in); err == nil || !strings.Contains(err.Error(), "inválida") {
			t.Fatalf("aceitou uma instalação incompleta: %+v: %v", in, err)
		}
	}
}

// O comando passa pelo cmd da estação, entre aspas, e quem olha os processos o vê: ele cabe numa linha, não leva segredo e não se esconde.
func TestComandoDaEstacao(t *testing.T) {
	pkg := []byte("o instalador, com patchd_enr_segredo dentro")
	sum := sha256.Sum256(pkg)
	cmd := WindowsCommand(pkg)
	if len(cmd) > 4000 || strings.ContainsAny(cmd, "%\r\n\t") || strings.Count(cmd, `"`) != 2 || !strings.HasSuffix(cmd, `exit $code"`) {
		t.Errorf("o cmd não leva este comando inteiro: %d caracteres\n%s", len(cmd), cmd)
	}
	for _, r := range cmd {
		if r > 126 {
			t.Fatalf("a página de código da estação trocaria o %q", r)
		}
	}
	for _, quer := range []string{hex.EncodeToString(sum[:]), "-ExecutionPolicy RemoteSigned", "msiexec.exe /i $msi /qn", `patchd\` + credential.FileName, "$code = 3"} {
		if !strings.Contains(cmd, quer) {
			t.Errorf("faltou %q em\n%s", quer, cmd)
		}
	}
	for _, ruim := range []string{"segredo", "encoded", "base64", "bypass", "hidden", " iex", "invoke-expression", "download"} {
		if strings.Contains(strings.ToLower(cmd), ruim) {
			t.Errorf("%q no comando da estação", ruim)
		}
	}
	if exitNotEnrolled != 3 {
		t.Error("o código de quem não se registrou mudou no Go, e não no script")
	}
}

// estacao faz as vezes do WinRM de um computador: a pergunta pelo resultado fica presa até o comando ter lido a entrada inteira.
type estacao struct {
	t      *testing.T
	saiu   int // o código do comando
	mu     sync.Mutex
	pedido string
	lido   []byte
	tudo   chan struct{}
}

// linha é uma conexão com ela: como a de verdade, leva uma pergunta de cada vez.
type linha struct {
	mu sync.Mutex
	e  *estacao
}

func (*linha) Transport(*winrm.Endpoint) error { return nil }

var fluxo = regexp.MustCompile(`(?s)<[a-z]*:?Stream([^>]*)>([^<]*)<`)

func (l *linha) Post(_ *winrm.Client, m *soap.SoapMessage) (string, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	const shell = "http://schemas.microsoft.com/wbem/wsman/1/windows/shell"
	responde := func(acao, texto string) (string, error) {
		return `<s:Envelope xmlns:s="http://www.w3.org/2003/05/soap-envelope" xmlns:a="http://schemas.xmlsoap.org/ws/2004/08/addressing" xmlns:rsp="` + shell +
			`"><s:Header><a:Action>` + acao + `</a:Action></s:Header><s:Body>` + texto + `</s:Body></s:Envelope>`, nil
	}
	e, corpo := l.e, m.String()
	switch {
	case strings.Contains(corpo, "/transfer/Create<"):
		return responde("http://schemas.xmlsoap.org/ws/2004/09/transfer/CreateResponse", "<rsp:Shell><rsp:ShellId>1</rsp:ShellId></rsp:Shell>")
	case strings.Contains(corpo, "/shell/Command<"):
		e.mu.Lock()
		defer e.mu.Unlock()
		e.pedido = corpo
		return responde(shell+"/CommandResponse", "<rsp:CommandResponse><rsp:CommandId>2</rsp:CommandId></rsp:CommandResponse>")
	case strings.Contains(corpo, "/shell/Send<"):
		p := fluxo.FindStringSubmatch(corpo)
		b, err := base64.StdEncoding.DecodeString(p[2])
		if err != nil {
			e.t.Error(err)
		}
		e.mu.Lock()
		defer e.mu.Unlock()
		e.lido = append(e.lido, b...)
		if strings.Contains(p[1], `End="true"`) {
			close(e.tudo)
		}
		return responde(shell+"/SendResponse", "<rsp:SendResponse/>")
	case strings.Contains(corpo, "/shell/Receive<"):
		select {
		case <-e.tudo:
			return responde(shell+"/ReceiveResponse", fmt.Sprintf(`<rsp:ReceiveResponse><rsp:CommandState CommandId="2" State="%s/CommandState/Done"><rsp:ExitCode>%d</rsp:ExitCode></rsp:CommandState></rsp:ReceiveResponse>`, shell, e.saiu))
		case <-time.After(15 * time.Second):
			return "", errors.New("http error 500: OperationTimeout")
		}
	}
	return responde("", "")
}

// O instalador vai inteiro enquanto a pergunta pelo resultado está presa. Por uma linha só, iria um pedaço a cada espera, e não chegava a tempo.
func TestInstalarPeloWinRM(t *testing.T) {
	pkg := bytes.Repeat([]byte("o instalador \x00\x03\x1a\r\n"), 60_000) // uns oito pedaços
	in := WindowsInstall{IP: "192.0.2.10", Username: `EXEMPLO\implanta`, Password: "a senha", Package: pkg}
	onde := winrm.NewEndpoint(in.IP, 5986, true, false, nil, nil, nil, time.Second)
	for saiu, quer := range map[int]error{0: nil, 1: ErrInstall, exitNotEnrolled: ErrNotEnrolled} {
		e := &estacao{t: t, saiu: saiu, tudo: make(chan struct{})}
		ctx, fim := context.WithTimeout(t.Context(), 10*time.Second)
		err := installAt(ctx, onde, func() winrm.Transporter { return &linha{e: e} }, in)
		fim()
		if !errors.Is(err, quer) || (quer == nil && err != nil) {
			t.Fatalf("saiu %d: %v (%v)", saiu, err, errors.Unwrap(err))
		}
		if !bytes.Equal(e.lido, pkg) {
			t.Errorf("chegaram %d bytes de %d", len(e.lido), len(pkg))
		}
		if !strings.Contains(html.UnescapeString(e.pedido), WindowsCommand(pkg)) || strings.Contains(e.pedido, "a senha") {
			t.Error("o comando não chegou como foi escrito")
		}
	}
}

// O que a estação responde não aparece no erro, e a demora se reconhece.
func TestErroDaEstacao(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		http.Error(w, "recebi "+string(b), http.StatusForbidden)
	}))
	defer srv.Close()
	u, _ := url.Parse(srv.URL)
	porta, _ := strconv.Atoi(u.Port())
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	in := WindowsInstall{IP: "127.0.0.1", Username: "conta", Password: "a senha", Package: []byte("patchd_enr_segredo")}
	err := installAt(t.Context(), winrm.NewEndpoint(u.Hostname(), porta, true, false, ca, nil, nil, 5*time.Second), ntlmLine, in)
	if err == nil || strings.Contains(err.Error(), "recebi") || errors.Unwrap(err) == nil {
		t.Errorf("%v", err)
	}
	// Sem a CA da estação, nem a senha vai.
	if err := installAt(t.Context(), winrm.NewEndpoint(u.Hostname(), porta, true, false, nil, nil, nil, 5*time.Second), ntlmLine, in); err == nil || !strings.Contains(fmt.Sprint(errors.Unwrap(err)), "certificate") {
		t.Errorf("certificado desconhecido: %v (%v)", err, errors.Unwrap(err))
	}
	ctx, fim := context.WithTimeout(t.Context(), time.Nanosecond)
	defer fim()
	if err := installAt(ctx, winrm.NewEndpoint(u.Hostname(), porta, true, false, ca, nil, nil, 5*time.Second), ntlmLine, in); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("sem tempo: %v", err)
	}
}

func TestSpecContains(t *testing.T) {
	s, err := ParseSpec("192.0.2.10-20")
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]bool{"192.0.2.10": true, "192.0.2.20": true, "192.0.2.9": false, "192.0.2.21": false, "::1": false, "invalid": false} {
		if got := s.Contains(ip); got != want {
			t.Errorf("%s: %t", ip, got)
		}
	}
}
