package siem

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

var quando = time.Date(2026, 12, 25, 15, 4, 5, 120e6, time.UTC)

const pc = "11111111-1111-4222-8333-444444444444"

// Num computador ocupado, o aviso de que o outro lado fechou demora mais do que o envio espera de verdade.
func init() { settle = 400 * time.Millisecond }

func rotulo(a string) string { return "ação " + a }

func TestEndereco(t *testing.T) {
	for in, quer := range map[string]string{
		"tls://siem.exemplo.local:6514": "tls://siem.exemplo.local:6514", "siem.exemplo.local": "tls://siem.exemplo.local:6514", " TCP://192.0.2.9/ ": "tcp://192.0.2.9:514",
		"udp://siem.exemplo.local:5514": "udp://siem.exemplo.local:5514", "tls://[2001:db8::9]:6514": "tls://[2001:db8::9]:6514",
		"http://siem.exemplo.local": "", "tls://ana:x@siem.exemplo.local": "", "tls://siem.exemplo.local:0": "", "tls://siem.exemplo.local:99999": "", "tls://siem.exemplo.local/a": "",
		"tls://": "", "tls://siem.exemplo.local?x=1": "", "tls://s\niem": "",
	} {
		c, err := ParseAddr(in)
		if got := c.String(); (err != nil) != (quer == "") || err == nil && got != quer {
			t.Errorf("%q: %q %v", in, got, err)
		}
	}
	if c, err := ParseAddr("  "); err != nil || c.On() {
		t.Error("vazio é desligado")
	}
}

// O que vem de fora (o nome do computador, o usuário digitado no login) não pode virar outro evento, nem outro campo.
func TestTextoDeForaNaoViraOutroEvento(t *testing.T) {
	mau := "x\n<104>1 2026-12-25T00:00:00Z a patchd - - - CEF:0|falso\r\nsuser=admin|\\= outcome=success \"},{\"a\":\"b"
	e := FromAudit(store.AuditEvent{ID: 9, At: quando, Username: mau, Action: "login.recusado", Target: mau, Detail: mau, Remote: "198.51.100.7", Hash: "abc"}, nil, func(string) string { return "a|b" })
	e.Action = "login.recusado\n<1>"
	for _, f := range []string{CEF, JSON} {
		l := e.Line(f, "patchd exemplo\n", "v1|2")
		if bytes.ContainsAny(l, "\r\n") {
			t.Errorf("%s quebrou a linha: %q", f, l)
		}
		if !bytes.HasPrefix(l, []byte("<109>1 2026-12-25T15:04:05.120Z patchdexemplo patchd - login.recusado<1> - ")) {
			t.Errorf("cabeçalho: %.120q", l)
		}
	}
	cef := e.cef("v1|2")
	if n := len(regexp.MustCompile(`(?:^|[^\\])\|`).FindAllString(cef[:strings.Index(cef, "rt=")], -1)); n != 7 {
		t.Errorf("%d separadores no CEF: %s", n, cef)
	}
	if n := strings.Count(cef, " suser="); n != 1 || strings.Count(cef, " outcome=") != 1 {
		t.Errorf("campo a mais: %s", cef)
	}
	var j struct {
		User struct{ Name string }
	}
	if err := json.Unmarshal([]byte(e.ecs("v1")), &j); err != nil || j.User.Name != mau {
		t.Errorf("JSON: %v %q", err, j.User.Name)
	}
}

func TestFormatos(t *testing.T) {
	e := FromAudit(store.AuditEvent{ID: 7, At: quando, Username: "EXEMPLO\\ana.souza", Source: "ad", Action: "admin_local.revelar", Target: pc, Detail: "motivo: chamado 12", Remote: "192.0.2.10",
		RequestID: "r1", Hash: "ff"}, map[string]string{pc: "PC-RECEPCAO"}, rotulo)
	if got, quer := string(e.Line(CEF, "patchd.exemplo.local", "v0.92.0")), `<108>1 2026-12-25T15:04:05.120Z patchd.exemplo.local patchd - admin_local.revelar - `+
		`CEF:0|patchd|patchd-server|v0.92.0|admin_local.revelar|ação admin_local.revelar|6|rt=1798211045120 externalId=auditoria-7 act=admin_local.revelar cat=iam outcome=success `+
		`src=192.0.2.10 suser=EXEMPLO\\ana.souza dhost=PC-RECEPCAO deviceExternalId=`+pc+` msg=motivo: chamado 12 cs1Label=alvo cs1=`+pc+
		` cs2Label=mitreAttack cs2=T1555 cs3Label=origemDaConta cs3=ad cs4Label=requestId cs4=r1 cs5Label=hashDaTrilha cs5=ff`; got != quer {
		t.Errorf("CEF:\n%s\n%s", got, quer)
	}
	_, texto, _ := strings.Cut(string(e.Line(JSON, "p", "v1")), " - {")
	var m map[string]any
	if err := json.Unmarshal([]byte("{"+texto), &m); err != nil {
		t.Fatal(err)
	}
	for caminho, quer := range map[string]string{"@timestamp": "2026-12-25T15:04:05.120Z", "event.action": "admin_local.revelar", "event.id": "auditoria-7", "event.outcome": "success", "user.name": "EXEMPLO\\ana.souza",
		"source.ip": "192.0.2.10", "host.name": "PC-RECEPCAO", "host.id": pc, "patchd.hash_da_trilha": "ff", "event.severity": "6", "threat.technique": "map[id:[T1555]]"} {
		var v any = m
		for i, k := range strings.Split(caminho, ".") {
			if mm, ok := v.(map[string]any); ok && !(i == 0 && caminho[0] == '@' && k != caminho) {
				v = mm[k]
			}
		}
		if fmt.Sprint(v) != quer {
			t.Errorf("%s: %v", caminho, v)
		}
	}
	// Pelo robô não há endereço; e a trilha quebrada, ou o destino trocado, não é um evento comum.
	x := FromAudit(store.AuditEvent{Action: "patch.aprovar", Remote: "telegram"}, nil, rotulo)
	if c := x.cef("v"); strings.Contains(c, "src=") || !strings.Contains(c, "cs6=telegram") {
		t.Error(c)
	}
	for _, c := range []struct {
		e    store.AuditEvent
		quer int
	}{
		{store.AuditEvent{Action: "auditoria.conferir", Detail: "QUEBRADA no evento 3"}, 10}, {store.AuditEvent{Action: "auditoria.conferir", Detail: "íntegra"}, 4},
		{store.AuditEvent{Action: "parametro.alterar", Target: AddrKey}, 8}, {store.AuditEvent{Action: "parametro.alterar", Target: "PATCHD_PANEL_TITLE"}, 5},
		{store.AuditEvent{Action: "acao.que_nao_existe"}, 2}, {store.AuditEvent{Action: "login.novo"}, 3}, {store.AuditEvent{Action: "cli.user.create"}, 6}, {store.AuditEvent{Action: "cli.qualquer.coisa"}, 4},
	} {
		if got := FromAudit(c.e, nil, rotulo).severity; got != c.quer {
			t.Errorf("%s %s: gravidade %d", c.e.Action, c.e.Target+c.e.Detail, got)
		}
	}
}

// O comando do terminal pode ter uma senha digitada: ele não sai do patchd.
func TestComandoDoTerminalNaoVai(t *testing.T) {
	for _, d := range []string{"sessão #4 · PowerShell · 60 s · net user ana Senha!Secreta · 5 s · x", "sessão #4 · PowerShell · 60 s · pelo Telegram · net user ana Senha!Secreta"} {
		e := FromAudit(store.AuditEvent{Action: "terminal.comando", Detail: d}, nil, rotulo)
		if l := string(e.Line(CEF, "p", "v")) + string(e.Line(JSON, "p", "v")); strings.Contains(l, "Secreta") || !strings.Contains(l, "sessão #4 · PowerShell · 60 s · o comando está na trilha") {
			t.Error(l)
		}
	}
}

// Toda técnica citada tem o formato do ATT&CK, e toda gravidade está na escala.
func TestCatalogo(t *testing.T) {
	tecnica := regexp.MustCompile(`^T1\d{3}(\.\d{3})?$`)
	for a, k := range kinds {
		if k.severity < 0 || k.severity > 10 || k.category == "" || slices.ContainsFunc(k.attack, func(x string) bool { return !tecnica.MatchString(x) }) {
			t.Errorf("%s: %+v", a, k)
		}
	}
	for _, a := range []string{MachineEnrolled, EnrollRefused, BadCredential, SameIdentity, OtherOrigin, Bait, Unisolated, NotAllowed, BIOSOpened, SupportTouched, AgentStopped, MissingSeen, ServerStarted, Started, Tested, Alive} {
		if _, ok := kinds[a]; !ok || label(a) == "" {
			t.Errorf("%s sem gravidade ou sem nome", a)
		}
	}
	if l := label(PostureAction("firewall", true)); l != "Proteção caiu: Firewall" {
		t.Error(l)
	}
	if k := kindOf(PostureAction("smb1", false)); k.severity != 1 {
		t.Errorf("%+v", k)
	}
}

// --- O outro lado --------------------------------------------------------------------

// coletor é um SIEM de mentira: lê por TLS (o tamanho na frente) ou por TCP (uma linha por evento).
type coletor struct {
	l     net.Listener
	mu    sync.Mutex
	ids   []string
	abre  []net.Conn
	quebr bool // fecha a conexão sem ler
}

var reID = regexp.MustCompile(`externalId=(\S+) act=(\S+)`)

func novoColetor(t *testing.T, l net.Listener, comTamanho bool) *coletor {
	c := &coletor{l: l}
	t.Cleanup(func() { c.para() })
	go func() {
		for {
			k, err := l.Accept()
			if err != nil {
				return
			}
			c.mu.Lock()
			quebra := c.quebr
			c.abre = append(c.abre, k)
			c.mu.Unlock()
			if quebra {
				_ = k.Close()
				continue
			}
			go func() {
				r := bufio.NewReader(k)
				for {
					var linha []byte
					if comTamanho {
						n, err := r.ReadString(' ')
						tam, bad := strconv.Atoi(strings.TrimSpace(n))
						if err != nil || bad != nil {
							return
						}
						linha = make([]byte, tam)
						if _, err := io.ReadFull(r, linha); err != nil {
							return
						}
					} else if linha, err = r.ReadBytes('\n'); err != nil {
						return
					}
					m := reID.FindSubmatch(linha)
					c.mu.Lock()
					if m == nil {
						c.ids = append(c.ids, "TORTO "+string(linha))
					} else if a := string(m[2]); a == Started || a == Alive || a == Tested {
						c.ids = append(c.ids, a)
					} else {
						c.ids = append(c.ids, string(m[1]))
					}
					c.mu.Unlock()
				}
			}()
		}
	}()
	return c
}

func (c *coletor) quebra(v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.quebr = v
}

func (c *coletor) para() {
	_ = c.l.Close()
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, k := range c.abre {
		_ = k.Close()
	}
	c.abre = nil
}

// chegou espera n eventos e os devolve, zerando.
func (c *coletor) chegou(t *testing.T, n int) []string {
	t.Helper()
	for fim := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		c.mu.Lock()
		if len(c.ids) >= n || time.Now().After(fim) {
			out := c.ids
			c.ids = nil
			c.mu.Unlock()
			return out
		}
		c.mu.Unlock()
	}
}

func certificado(t *testing.T, nome string) (tls.Certificate, []byte) {
	t.Helper()
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	m := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: nome}, DNSNames: []string{nome}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, m, m, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func escuta(t *testing.T) net.Listener {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// bancada: o envio com o relógio do teste; "siem.exemplo.local" e "novo.exemplo.local" levam aos coletores de cada um.
type bancada struct {
	*Shipper
	st    *store.Memory
	agora time.Time
	cfg   Config
	leva  map[string]string
}

func novaBancada(ca []byte) *bancada {
	b := &bancada{st: store.NewMemory(), agora: quando, leva: map[string]string{}}
	b.Shipper = &Shipper{Store: b.st, Config: func() Config { return b.cfg }, Label: rotulo, Host: "patchd.exemplo.local", Version: "v1", CA: ca, Logger: slog.New(slog.DiscardHandler),
		Now: func() time.Time { return b.agora }, Names: func(context.Context) (map[string]string, error) { return map[string]string{pc: "PC-1"}, nil },
		Dial: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if to := b.leva[addr]; to != "" {
				return (&net.Dialer{}).DialContext(ctx, network, to)
			}
			return nil, errors.New("connection refused")
		}}
	return b
}

func (b *bancada) audita(t *testing.T, n int) {
	t.Helper()
	for range n {
		if err := b.st.RecordAudit(t.Context(), store.AuditEvent{At: b.agora, Username: "ana", Action: "patch.aprovar"}); err != nil {
			t.Fatal(err)
		}
	}
}

func (b *bancada) passo(t *testing.T) store.SIEMState {
	t.Helper()
	b.agora = b.agora.Add(3 * time.Minute)
	if err := b.Step(t.Context()); err != nil {
		t.Fatal(err)
	}
	st, _, _ := b.st.SIEMState(t.Context())
	return st
}

// Do começo ao fim, por TLS: o que é de antes de ligar não vai; nada se perde com o SIEM fora do ar; a troca do destino aparece no antigo.
func TestEnvioDoComecoAoFim(t *testing.T) {
	ctx := t.Context()
	cert, ca := certificado(t, "siem.exemplo.local")
	porTLS := func(l net.Listener) net.Listener {
		return tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	}
	l := escuta(t)
	col := novoColetor(t, porTLS(l), true)
	b := novaBancada(ca)
	b.leva["siem.exemplo.local:6514"] = l.Addr().String()

	b.audita(t, 3)
	if b.passo(t); len(col.chegou(t, 0)) != 0 {
		t.Fatal("desligado, e mandou")
	}
	b.cfg, _ = ParseAddr("tls://siem.exemplo.local")
	b.cfg.Format = CEF
	b.passo(t)
	b.audita(t, 2)
	_ = b.st.RecordSecurity(ctx, store.SecurityEvent{At: b.agora, Action: Bait, MachineID: pc})
	if st := b.passo(t); st.Sent != 3 || st.AuditID != 5 || st.SecurityID != 1 || st.Failing != nil {
		t.Errorf("%+v", st)
	}
	if got := col.chegou(t, 4); !slices.Equal(got, []string{Started, "auditoria-4", "auditoria-5", "seguranca-1"}) {
		t.Fatalf("chegou %q", got)
	}
	// O SIEM cai. Mais do que um lote espera, e a próxima tentativa demora cada vez mais.
	col.para()
	b.audita(t, batch+5)
	st := b.passo(t)
	if st.Failing == nil || !strings.Contains(st.Problem, "recusou a conexão") && !strings.Contains(st.Problem, "fechou a conexão") || st.AuditID != 5 {
		t.Fatalf("caiu: %+v", st)
	}
	desde := *st.Failing
	b.agora = b.agora.Add(time.Second)
	if err := b.Step(ctx); err != nil {
		t.Fatal(err)
	}
	l2 := escuta(t)
	col2 := novoColetor(t, porTLS(l2), true)
	b.leva["siem.exemplo.local:6514"] = l2.Addr().String()
	if err := b.Step(ctx); err != nil { // ainda na espera
		t.Fatal(err)
	}
	if st, _, _ := b.st.SIEMState(ctx); st.Failing == nil || !st.Failing.Equal(desde) {
		t.Errorf("tentou antes da hora: %+v", st)
	}
	if st := b.passo(t); st.Failing != nil || st.Problem != "" || st.AuditID != 5+batch+5 {
		t.Fatalf("voltou: %+v", st)
	}
	got := col2.chegou(t, batch+5)
	got = slices.DeleteFunc(got, func(s string) bool { return s == Alive })
	if len(got) != batch+5 || got[0] != "auditoria-6" || got[len(got)-1] != fmt.Sprintf("auditoria-%d", 5+batch+5) || !slices.IsSortedFunc(got, func(x, y string) int { return len(x) - len(y) }) {
		t.Fatalf("depois da queda, %d eventos: %q … %q", len(got), got[0], got[len(got)-1])
	}
	// Alguém troca o destino: o antigo ainda recebe a troca; o novo começa do que vem depois.
	l3 := escuta(t)
	col3 := novoColetor(t, l3, false)
	b.leva["novo.exemplo.local:514"] = l3.Addr().String()
	_ = b.st.RecordAudit(ctx, store.AuditEvent{At: b.agora, Username: "rui", Action: "parametro.alterar", Target: AddrKey})
	b.cfg, _ = ParseAddr("tcp://novo.exemplo.local")
	b.passo(t)
	ultimo := fmt.Sprintf("auditoria-%d", 5+batch+5+1)
	if got := col2.chegou(t, 1); !slices.Contains(got, ultimo) {
		t.Errorf("o destino antigo não soube da troca: %q", got)
	}
	if got := col3.chegou(t, 1); !slices.Equal(got, []string{Alive}) {
		t.Errorf("o novo: %q", got)
	}
	// Desligado: esquece até onde foi. O que ficou na fila antes de desligar ainda vai.
	b.audita(t, 1)
	b.cfg = Config{}
	b.passo(t)
	if got := col3.chegou(t, 1); !slices.Equal(got, []string{fmt.Sprintf("auditoria-%d", 5+batch+5+2)}) {
		t.Errorf("ao desligar: %q", got)
	}
	if _, ok, _ := b.st.SIEMState(ctx); ok {
		t.Error("desligado, e o estado ficou")
	}
}

// Parado, sem nada na fila, o SIEM ainda recebe um sinal por hora.
func TestSinalDeVida(t *testing.T) {
	l := escuta(t)
	col := novoColetor(t, l, false)
	b := novaBancada(nil)
	b.leva["siem.exemplo.local:514"] = l.Addr().String()
	b.cfg, _ = ParseAddr("tcp://siem.exemplo.local")
	b.audita(t, 1)
	b.passo(t)
	b.audita(t, 1)
	for range 40 { // duas horas
		b.passo(t)
	}
	vivo := 0
	for _, id := range col.chegou(t, 4) {
		if id == Alive {
			vivo++
		}
	}
	if vivo != 1 && vivo != 2 {
		t.Errorf("%d sinais de vida em duas horas", vivo)
	}
}

// O SIEM que aceita a conexão e a fecha não recebeu nada: o lote fica.
func TestConexaoFechadaNaoContaComoEntregue(t *testing.T) {
	l := escuta(t)
	col := novoColetor(t, l, false)
	col.quebra(true)
	b := novaBancada(nil)
	b.leva["siem.exemplo.local:514"] = l.Addr().String()
	b.cfg, _ = ParseAddr("tcp://siem.exemplo.local")
	b.passo(t)
	b.audita(t, 2)
	if st := b.passo(t); st.Sent != 0 || st.Failing == nil {
		t.Errorf("%+v", st)
	}
	col.quebra(false)
	if st := b.passo(t); st.Sent != 2 || st.Failing != nil {
		t.Errorf("voltou: %+v", st)
	}
}

// Quem se põe no lugar do SIEM não recebe nada: o certificado é conferido.
func TestSIEMFalso(t *testing.T) {
	cert, _ := certificado(t, "siem.exemplo.local")
	outra, ca := certificado(t, "outro.exemplo.local")
	for nome, c := range map[string]struct {
		cert tls.Certificate
		quer string
	}{"de outra CA": {cert, "não é de uma CA conhecida"}, "de outro nome": {outra, "é de outro nome"}} {
		l := escuta(t)
		novoColetor(t, tls.NewListener(l, &tls.Config{Certificates: []tls.Certificate{c.cert}, MinVersion: tls.VersionTLS12}), true)
		b := novaBancada(ca)
		b.leva["siem.exemplo.local:6514"] = l.Addr().String()
		b.cfg, _ = ParseAddr("siem.exemplo.local")
		if st := b.passo(t); !strings.Contains(st.Problem, c.quer) {
			t.Errorf("%s: %+v", nome, st)
		}
	}
	// E o que não fala TLS.
	l := escuta(t)
	go func() {
		for {
			k, err := l.Accept()
			if err != nil {
				return
			}
			_, _ = k.Write([]byte("220 smtp exemplo pronto\r\n"))
		}
	}()
	defer l.Close()
	b := novaBancada(ca)
	b.leva["siem.exemplo.local:6514"] = l.Addr().String()
	b.cfg, _ = ParseAddr("siem.exemplo.local")
	if st := b.passo(t); !strings.Contains(st.Problem, "não fala TLS") {
		t.Errorf("%+v", st)
	}
}

// Por UDP, cada evento é um datagrama, inteiro ou cortado sem partir uma letra.
func TestUDP(t *testing.T) {
	p, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	c := conn{cfg: Config{Scheme: "udp", Addr: "siem.exemplo.local:514"}, dial: func(ctx context.Context, n, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, p.LocalAddr().String())
	}}
	defer c.close()
	if err := c.send(t.Context(), [][]byte{[]byte("um"), []byte("x" + strings.Repeat("é", maxDatagram))}); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 64<<10)
	_ = p.SetReadDeadline(time.Now().Add(5 * time.Second))
	n, _, err := p.ReadFrom(b)
	if err != nil || string(b[:n]) != "um" {
		t.Errorf("%q %v", b[:n], err)
	}
	if n, _, err = p.ReadFrom(b); err != nil || n != maxDatagram-1 || !strings.HasSuffix(string(b[:n]), "é") {
		t.Errorf("%d bytes, fim %q, %v", n, b[max(n-3, 0):n], err)
	}
}

// Com o SIEM fora do ar por semanas, o que esperou demais sai: a fila não cresce sem fim.
func TestFilaNaoCresceSemFim(t *testing.T) {
	b := novaBancada(nil)
	b.cfg, _ = ParseAddr("tcp://siem.exemplo.local")
	b.passo(t)
	for dia := range 30 {
		_ = b.st.RecordSecurity(t.Context(), store.SecurityEvent{At: b.agora, Action: Bait, Detail: fmt.Sprint(dia)})
		b.agora = b.agora.Add(24 * time.Hour)
		if st := b.passo(t); st.Failing == nil {
			t.Fatalf("%+v", st)
		}
	}
	if l, _ := b.st.SecurityEventsAfter(t.Context(), 0, 100); len(l) == 0 || len(l) > 8 {
		t.Errorf("%d eventos esperando depois de 30 dias", len(l))
	}
}

// A conexão que cai no meio do envio aparece de três jeitos no sistema, e a tela diz a mesma coisa para todos, em português.
func TestExplicaAConexaoQueCaiu(t *testing.T) {
	for _, e := range []error{&net.OpError{Op: "write", Net: "tcp", Err: os.NewSyscallError("write", syscall.EPIPE)}, &net.OpError{Op: "read", Net: "tcp", Err: os.NewSyscallError("read", syscall.ECONNRESET)}, io.EOF} {
		if s := Explain(e); s != "o SIEM fechou a conexão" {
			t.Errorf("%v: %q", e, s)
		}
	}
}
