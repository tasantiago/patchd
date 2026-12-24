package isolate

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

func ap(s string) netip.AddrPort { return netip.MustParseAddrPort(s) }
func ip(s string) netip.Addr     { return netip.MustParseAddr(s) }

// Nenhum endereço nem porta se perde nem sobra: as faixas mais o permitido dão o todo.
func TestFaixas(t *testing.T) {
	got := otherAddrs([]netip.Addr{ip("192.0.2.10"), ip("192.0.2.11"), ip("198.51.100.1"), ip("2001:db8::5")})
	want := []string{"0.0.0.0-126.255.255.255", "128.0.0.0-192.0.2.9", "192.0.2.12-198.51.100.0", "198.51.100.2-255.255.255.255",
		"::2-2001:db8::4", "2001:db8::6-ffff:ffff:ffff:ffff:ffff:ffff:ffff:ffff"}
	if !slices.Equal(got, want) {
		t.Errorf("endereços:\n%q\nquero\n%q", got, want)
	}
	// Nas bordas: o primeiro e o último endereço, e um da própria máquina (já de fora).
	got = otherAddrs([]netip.Addr{ip("0.0.0.0"), ip("127.0.0.1"), ip("255.255.255.255"), ip("0.0.0.2")})
	if want := []string{"0.0.0.1", "0.0.0.3-126.255.255.255", "128.0.0.0-255.255.255.254"}; !slices.Equal(got[:3], want) {
		t.Errorf("bordas: %q", got)
	}
	for in, want := range map[string]string{"": "0-65535", "53": "0-52,54-65535", "443 8443": "0-442,444-8442,8444-65535",
		"67 68": "0-66,69-65535", "1": "0,2-65535", "65535": "0-65534", "65534": "0-65533,65535"} {
		var keep []uint16
		for _, f := range strings.Fields(in) {
			var n uint16
			_, _ = fmt.Sscan(f, &n)
			keep = append(keep, n)
		}
		if got := otherPorts(keep...); got != want {
			t.Errorf("portas %q: %q, quero %q", in, got, want)
		}
	}
}

// As regras do Windows, lidas como o firewall as lê: o que passa e o que não passa.
func TestRegrasDoWindows(t *testing.T) {
	p := Plan{Servers: []netip.AddrPort{ap("192.0.2.10:8443"), ap("203.0.113.7:443")}, DNS: []netip.Addr{ip("192.0.2.53"), ip("192.0.2.10")}}.Normalize()
	rules := winRules(p)
	for _, c := range []struct {
		dir, proto, addr string
		port             int
		pass             bool
	}{
		{"out", "TCP", "192.0.2.10", 8443, true}, {"out", "TCP", "203.0.113.7", 443, true},
		{"out", "TCP", "192.0.2.10", 445, false}, {"out", "TCP", "203.0.113.7", 80, false}, {"out", "TCP", "192.0.2.10", 443, false},
		{"out", "UDP", "192.0.2.53", 53, true}, {"out", "TCP", "192.0.2.53", 53, true}, {"out", "UDP", "192.0.2.10", 53, true},
		{"out", "TCP", "192.0.2.53", 445, false}, {"out", "UDP", "192.0.2.53", 389, false},
		{"out", "UDP", "255.255.255.255", 67, true}, {"out", "UDP", "198.51.100.9", 53, false}, {"out", "UDP", "198.51.100.9", 443, false},
		{"out", "TCP", "198.51.100.9", 443, false}, {"out", "TCP", "2001:db8::1", 443, false}, {"out", "UDP", "ff02::1:2", 547, true},
		{"in", "TCP", "192.0.2.10", 3389, false}, {"in", "TCP", "198.51.100.9", 445, false}, {"in", "UDP", "198.51.100.9", 137, false},
		{"in", "UDP", "192.0.2.1", 68, true}, {"out", "TCP", "127.0.0.1", 5000, true},
	} {
		blocked := slices.ContainsFunc(rules, func(r []string) bool { return ruleMatches(t, r, c.dir, c.proto, ip(c.addr), c.port) })
		if blocked == c.pass {
			t.Errorf("%s %s %s:%d: bloqueado=%v, quero %v", c.dir, c.proto, c.addr, c.port, blocked, !c.pass)
		}
	}
}

// ruleMatches: a regra pega este pacote? O teste lê os mesmos textos que vão ao netsh.
func ruleMatches(t *testing.T, rule []string, dir, proto string, a netip.Addr, port int) bool {
	t.Helper()
	f := map[string]string{}
	for _, x := range rule {
		k, v, _ := strings.Cut(x, "=")
		f[k] = v
	}
	if f["action"] != "block" {
		t.Fatalf("regra que não bloqueia: %q", rule)
	}
	if f["dir"] != dir || f["protocol"] != proto {
		return false
	}
	if l := f["remoteip"]; l != "" && !slices.ContainsFunc(strings.Split(l, ","), func(s string) bool {
		from, to, ok := strings.Cut(s, "-")
		if !ok {
			to = from
		}
		lo, hi := ip(from), ip(to)
		return lo.Is4() == a.Is4() && lo.Compare(a) <= 0 && a.Compare(hi) <= 0
	}) {
		return false
	}
	ports := f["remoteport"] + f["localport"]
	return ports == "" || slices.ContainsFunc(strings.Split(ports, ","), func(s string) bool {
		var lo, hi int
		if n, _ := fmt.Sscanf(s, "%d-%d", &lo, &hi); n == 1 {
			hi = lo
		}
		return lo <= port && port <= hi
	})
}

// netsh finge o firewall do Windows: guarda as regras por nome e o estado das três redes.
type netsh struct {
	rules map[string]int
	off   map[string]bool
	fail  string // o comando que contém isto falha
	calls []string
}

func (n *netsh) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	line := strings.Join(args, " ")
	n.calls = append(n.calls, line)
	if n.fail != "" && strings.Contains(line, n.fail) {
		return nil, errors.New("falhou")
	}
	name := ""
	for _, a := range args {
		if v, ok := strings.CutPrefix(a, "name="); ok && name == "" {
			name = v
		}
	}
	switch {
	case strings.Contains(line, "add rule"):
		n.rules[name]++
	case strings.Contains(line, "show rule"), strings.Contains(line, "delete rule"):
		if n.rules[name] == 0 {
			return nil, errors.New("nenhuma regra")
		}
		if strings.Contains(line, "delete") {
			delete(n.rules, name)
		}
	case strings.Contains(line, "set rule"):
		n.rules[strings.TrimPrefix(args[len(args)-1], "name=")] += n.rules[name]
		delete(n.rules, name)
	case args[1] == "set":
		n.off[args[2]] = args[4] == "off"
	}
	return nil, nil
}

func newWin(n *netsh, ps []winProfile, role string) winFirewall {
	return winFirewall{run: n, netsh: `C:\Windows\System32\netsh.exe`, enable: "yes", profiles: func() ([]winProfile, error) { return ps, nil }, role: func() string { return role }}
}

func TestFirewallDoWindows(t *testing.T) {
	n := &netsh{rules: map[string]int{}, off: map[string]bool{"publicprofile": true}}
	w := newWin(n, []winProfile{{Name: "domainprofile"}, {Name: "privateprofile"}, {Name: "publicprofile", Off: true}}, "")
	p := Plan{Servers: []netip.AddrPort{ap("192.0.2.10:443")}, DNS: []netip.Addr{ip("192.0.2.53")}}
	undo, err := w.Apply(t.Context(), p)
	if err != nil || !slices.Equal(undo, []string{"publicprofile"}) || n.off["publicprofile"] || !w.Active(t.Context()) {
		t.Fatalf("isolar: desfazer=%q err=%v desligadas=%v", undo, err, n.off)
	}
	total := n.rules[RuleName]
	if total != len(winRules(p)) || len(n.rules) != 1 {
		t.Fatalf("regras: %v", n.rules)
	}
	// De novo (outro endereço): as novas entram antes de as velhas saírem, e não se somam.
	n.calls = nil
	if _, err := w.Apply(t.Context(), p); err != nil || n.rules[RuleName] != total {
		t.Fatalf("de novo: %v %v", n.rules, err)
	}
	add := slices.IndexFunc(n.calls, func(s string) bool { return strings.Contains(s, "add rule") })
	del := slices.IndexFunc(n.calls, func(s string) bool { return strings.HasSuffix(s, "delete rule name="+RuleName) })
	if add < 0 || del < add {
		t.Errorf("a máquina ficou solta na troca: %q", n.calls)
	}
	if err := w.Remove(t.Context(), undo); err != nil || len(n.rules) != 0 || !n.off["publicprofile"] || w.Active(t.Context()) {
		t.Fatalf("voltar: %v regras=%v desligadas=%v", err, n.rules, n.off)
	}
	// Uma regra que não entra não deixa as outras pelo caminho.
	n.fail = "dir=out"
	if _, err := w.Apply(t.Context(), p); err == nil || len(n.rules) != 0 {
		t.Errorf("regra recusada: err=%v regras=%v", err, n.rules)
	}
}

func TestQuemNaoPodeSerIsolado(t *testing.T) {
	for want, w := range map[string]winFirewall{
		"ignorar as regras locais": newWin(nil, []winProfile{{OnlyByGPO: true}}, ""),
		"desligado":                newWin(nil, []winProfile{{Off: true, OffByGPO: true}}, ""),
		"controlador":              newWin(nil, nil, "é um controlador"),
	} {
		if why := w.Refusal(); !strings.Contains(why, want) {
			t.Errorf("%s: %q", want, why)
		}
	}
	if why := newWin(nil, []winProfile{{Off: true}}, "").Refusal(); why != "" {
		t.Errorf("firewall desligado sem política: %q", why)
	}
}

// fake finge o firewall.
type fake struct {
	on      bool
	plan    Plan
	applies int
	undone  []string
	why     string
	err     error // do Apply
	stuck   error // do Remove
}

func (f *fake) Refusal() string { return f.why }
func (f *fake) Apply(_ context.Context, p Plan) ([]string, error) {
	f.applies++
	if f.err != nil {
		return []string{"x"}, f.err
	}
	f.on, f.plan = true, p
	return []string{"x"}, nil
}
func (f *fake) Remove(_ context.Context, undo []string) error {
	if f.stuck != nil {
		return f.stuck
	}
	f.on, f.undone = false, undo
	return nil
}
func (f *fake) Active(context.Context) bool { return f.on }

type bancada struct {
	*Isolator
	f     *fake
	agora time.Time
	reach error
	nomes map[string][]netip.Addr
	dns   []string
	logs  []string
}

func nova(t *testing.T, dir string, f *fake) *bancada {
	t.Helper()
	b := &bancada{f: f, agora: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC), dns: []string{"192.0.2.53"},
		nomes: map[string][]netip.Addr{"patchd.exemplo.local": {ip("192.0.2.10")}}}
	i := newIsolator(f, dir, func(msg string, args ...any) { b.logs = append(b.logs, fmt.Sprint(append([]any{msg}, args...)...)) })
	i.now = func() time.Time { return b.agora }
	i.Addrs = func() []string { return []string{"patchd.exemplo.local:8443", "rele.exemplo.local:443"} }
	i.DNS = func() []string { return b.dns }
	i.Reach = func(context.Context) error { return b.reach }
	i.resolve = func(_ context.Context, h string) ([]netip.Addr, error) {
		if a, ok := b.nomes[h]; ok {
			return a, nil
		}
		return nil, errors.New("nome não encontrado")
	}
	i.local = func() []netip.Addr { return []netip.Addr{ip("192.0.2.77")} }
	i.blocked = func(context.Context, netip.AddrPort) bool { return true }
	i.sleep = func(context.Context, time.Duration) {}
	b.Isolator = i
	return b
}

func ate(b *bancada, d time.Duration) jobs.IsolateParams {
	return jobs.IsolateParams{Until: b.agora.Add(d)}
}

func TestIsolarEVoltar(t *testing.T) {
	dir := t.TempDir()
	b := nova(t, dir, &fake{})
	if b.Report() != nil {
		t.Fatal("começou isolada")
	}
	detail, err := b.Do(t.Context(), 7, ate(b, 24*time.Hour))
	r := b.Report()
	if err != nil || !b.f.on || r == nil || r.JobID != 7 || !r.Proven || !r.Until.Equal(b.agora.Add(24*time.Hour)) {
		t.Fatalf("isolar: %q %v %+v", detail, err, r)
	}
	if got := b.f.plan.String(); got != "192.0.2.10:8443, DNS 192.0.2.53" {
		t.Errorf("permitido: %s", got)
	}
	// Prorrogar guarda o começo, e o prazo tem teto.
	b.agora = b.agora.Add(time.Hour)
	if _, err := b.Do(t.Context(), 8, ate(b, 500*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if r := b.Report(); r.JobID != 8 || !r.Until.Equal(b.agora.Add(jobs.MaxIsolation)) || !r.Since.Equal(b.agora.Add(-time.Hour)) {
		t.Errorf("prorrogado: %+v", r)
	}
	// Depois do reinício, o agente novo sabe que está isolado e repõe as regras que se perderam.
	b2 := nova(t, dir, &fake{})
	b2.agora = b.agora
	if b2.Report() == nil || b2.Tick(t.Context()) || !b2.f.on {
		t.Fatalf("depois do reinício: %+v ligado=%v", b2.Report(), b2.f.on)
	}
	if detail, err := b2.Do(t.Context(), 9, jobs.IsolateParams{Release: true}); err != nil || b2.f.on || b2.Report() != nil || detail != "de volta à rede" {
		t.Fatalf("voltar: %q %v", detail, err)
	}
	if !slices.Contains(b2.f.undone, "x") {
		t.Errorf("o que devolver ao firewall se perdeu: %q", b2.f.undone)
	}
	if _, err := os.Stat(filepath.Join(dir, stateFile)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("o estado ficou: %v", err)
	}
	if detail, err := b2.Do(t.Context(), 10, jobs.IsolateParams{Release: true}); err != nil || !strings.Contains(detail, "não estava") {
		t.Errorf("voltar de novo: %q %v", detail, err)
	}
}

// Sem alcançar o servidor, ninguém soltaria a máquina: o isolamento se desfaz na hora.
func TestSemServidorDesfaz(t *testing.T) {
	b := nova(t, t.TempDir(), &fake{})
	b.reach = errors.New("sem resposta")
	if _, err := b.Do(t.Context(), 1, ate(b, time.Hour)); err == nil || b.f.on || b.Report() != nil || !strings.Contains(err.Error(), "foi desfeito") {
		t.Fatalf("err=%v ligado=%v", err, b.f.on)
	}
	b.f.stuck = errors.New("preso")
	if _, err := b.Do(t.Context(), 2, ate(b, time.Hour)); err == nil || !strings.Contains(err.Error(), "não foi desfeito") || b.Report() == nil {
		t.Fatalf("sem desfazer: err=%v", err)
	}
	b.f.stuck = nil // e o prazo ainda a solta
	b.agora = b.agora.Add(2 * time.Hour)
	if !b.Tick(t.Context()) || b.f.on {
		t.Error("o prazo não soltou")
	}
	// As regras que falham no meio também.
	b.f.err, b.reach = errors.New("recusada"), nil
	if _, err := b.Do(t.Context(), 3, ate(b, time.Hour)); err == nil || b.Report() != nil {
		t.Errorf("regra com erro: %v %+v", err, b.Report())
	}
}

func TestRecusas(t *testing.T) {
	b := nova(t, t.TempDir(), &fake{})
	try := func(what string) {
		t.Helper()
		if _, err := b.Do(t.Context(), 1, ate(b, time.Hour)); !errors.Is(err, jobs.ErrRefused) || b.f.applies != 0 {
			t.Errorf("%s: %v (regras aplicadas %d vezes)", what, err, b.f.applies)
		}
	}
	b.nomes["patchd.exemplo.local"] = []netip.Addr{ip("192.0.2.77")}
	try("o próprio servidor")
	b.nomes["patchd.exemplo.local"] = []netip.Addr{ip("127.0.0.1")}
	try("o servidor pelo endereço local")
	b.nomes["patchd.exemplo.local"] = []netip.Addr{ip("192.0.2.10")}
	b.f.why = "é um controlador de domínio"
	try("controlador")
	b.f.why = ""
	b.agora = b.agora.Add(-2 * time.Hour)
	p := ate(b, time.Hour)
	b.agora = b.agora.Add(2 * time.Hour)
	if _, err := b.Do(t.Context(), 1, p); !errors.Is(err, jobs.ErrRefused) {
		t.Errorf("prazo passado: %v", err)
	}
	b.nomes = nil
	if _, err := b.Do(t.Context(), 1, ate(b, time.Hour)); err == nil || b.f.applies != 0 {
		t.Errorf("sem saber o endereço do servidor: %v", err)
	}
}

func TestConferencia(t *testing.T) {
	dir := t.TempDir()
	b := nova(t, dir, &fake{})
	if _, err := b.Do(t.Context(), 1, ate(b, 3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if b.Tick(t.Context()) || b.f.applies != 1 {
		t.Errorf("nada mudou, e as regras foram trocadas (%d)", b.f.applies)
	}
	// O servidor mudou de endereço: o novo entra, e o anterior continua.
	b.nomes["patchd.exemplo.local"] = []netip.Addr{ip("192.0.2.20")}
	b.Tick(t.Context())
	if got := b.f.plan.String(); got != "192.0.2.10:8443, 192.0.2.20:8443, DNS 192.0.2.53" {
		t.Errorf("endereço novo: %s", got)
	}
	// Outra rede: o que valia na anterior sai.
	b.dns, b.nomes = []string{"198.51.100.1"}, map[string][]netip.Addr{"rele.exemplo.local": {ip("203.0.113.7")}}
	b.Tick(t.Context())
	if got := b.f.plan.String(); got != "203.0.113.7:443, DNS 198.51.100.1" {
		t.Errorf("outra rede: %s", got)
	}
	// Sem rede nenhuma: fica o que valia, e o prazo continua contando.
	b.nomes = nil
	b.f.on = false
	if b.Tick(t.Context()); !b.f.on || b.f.plan.String() != "203.0.113.7:443, DNS 198.51.100.1" {
		t.Errorf("sem rede: ligado=%v %s", b.f.on, b.f.plan)
	}
	// Desfeito no próprio computador (o comando apaga o estado): não se repõe.
	if err := os.Remove(filepath.Join(dir, stateFile)); err != nil {
		t.Fatal(err)
	}
	if !b.Tick(t.Context()) || b.f.on || b.Report() != nil {
		t.Error("o agente repôs o que o administrador do computador desfez")
	}
}

func TestPrazoEEstadoIlegivel(t *testing.T) {
	dir := t.TempDir()
	b := nova(t, dir, &fake{})
	if _, err := b.Do(t.Context(), 1, ate(b, time.Hour)); err != nil {
		t.Fatal(err)
	}
	b.agora = b.agora.Add(time.Hour)
	b.f.stuck = errors.New("ocupado")
	if b.Tick(t.Context()) || b.Report() == nil {
		t.Error("não soltou, e disse que soltou")
	}
	b.f.stuck = nil
	if !b.Tick(t.Context()) || b.f.on {
		t.Error("o prazo não soltou")
	}
	if err := os.WriteFile(filepath.Join(dir, stateFile), []byte("{quebrado"), 0o600); err != nil {
		t.Fatal(err)
	}
	b = nova(t, dir, &fake{on: true})
	if !b.Tick(t.Context()) || b.f.on {
		t.Error("com o estado ilegível, a máquina ficaria presa")
	}
}

func TestServerAddr(t *testing.T) {
	for in, want := range map[string]string{"https://patchd.exemplo.local": "patchd.exemplo.local:443", "https://192.0.2.1:8443/": "192.0.2.1:8443",
		"http://p": "p:80", "https://[2001:db8::1]:9": "[2001:db8::1]:9", "": ""} {
		if got := ServerAddr(in); got != want {
			t.Errorf("%q: %q", in, got)
		}
	}
}

// O nftables instalado depois do agente vale sem reiniciar o serviço.
func TestNftablesInstaladoDepoisDoAgente(t *testing.T) {
	tem := false
	i := newIsolator(nftFirewall{exists: func() bool { return tem }}, t.TempDir(), func(string, ...any) {})
	if _, err := i.Do(t.Context(), 1, jobs.IsolateParams{Until: time.Now().Add(time.Hour)}); i.Able() || err == nil || !strings.Contains(err.Error(), "nftables") {
		t.Errorf("sem o nftables: %v %v", i.Able(), err)
	}
	if tem = true; !i.Able() {
		t.Error("com o nftables, ainda diz que não isola")
	}
}

// A isca mexida isola sem esperar o servidor, por um dia, e o painel sabe que foi ela, também depois do reinício.
func TestIscaIsolaSozinha(t *testing.T) {
	dir := t.TempDir()
	b := nova(t, dir, &fake{})
	if err := b.Bait(t.Context()); err != nil || !b.f.on {
		t.Fatalf("não isolou: %v", err)
	}
	b2 := nova(t, dir, &fake{})
	for _, x := range []*bancada{b, b2} {
		if r := x.Report(); r == nil || !r.Bait || r.JobID != 0 || !r.Until.Equal(b.agora.Add(BaitHours)) {
			t.Errorf("situação: %+v", r)
		}
	}
	if _, err := b.Do(t.Context(), 3, jobs.IsolateParams{Release: true}); err != nil || b.f.on || b.Report() != nil {
		t.Errorf("a TI não soltou: %v", err)
	}
	// Isolado pela TI, a isca não troca o prazo nem quem pediu.
	if _, err := b.Do(t.Context(), 7, ate(b, time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := b.Bait(t.Context()); err != nil {
		t.Error(err)
	}
	if r := b.Report(); r.JobID != 7 || r.Bait || !r.Until.Equal(b.agora.Add(time.Hour)) || b.f.applies != 2 {
		t.Errorf("a isca mexeu no isolamento da TI: %+v, %d vezes", r, b.f.applies)
	}
	// Sem poder isolar, ou sem alcançar o servidor depois, diz por quê e não deixa a máquina pela metade.
	c := nova(t, t.TempDir(), &fake{why: "este computador não tem o nftables"})
	if err := c.Bait(t.Context()); err == nil || !strings.Contains(err.Error(), "nftables") || c.Report() != nil {
		t.Errorf("sem o firewall: %v", err)
	}
	c.f.why, c.reach = "", errors.New("sem resposta")
	if err := c.Bait(t.Context()); err == nil || c.f.on || c.Report() != nil {
		t.Errorf("sem o servidor: %v, ligado=%v", err, c.f.on)
	}
}
