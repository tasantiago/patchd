package isolate

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// pfFalso é o pfctl de mentira: guarda o trecho, as fichas e a conta da regra.
type pfFalso struct {
	t        *testing.T
	trocadas bool // as regras principais não chamam as da Apple
	regras   string
	fichas   []string
	n        int
	barrados int
	falha    string // o começo do comando que dá errado
	comandos []string
}

func (f *pfFalso) run(_ context.Context, stdin string, args ...string) (string, error) {
	cmd := strings.Join(args, " ")
	f.comandos = append(f.comandos, cmd)
	const alt = "No ALTQ support in kernel\nALTQ related functions disabled\n"
	if f.falha != "" && strings.HasPrefix(cmd, f.falha) {
		return alt, errors.New("exit status 1")
	}
	switch cmd {
	case "-sr":
		if f.trocadas {
			return alt + "pass all\n", nil
		}
		return alt + "scrub-anchor \"com.apple/*\" all fragment reassemble\nanchor \"com.apple/*\" all\n", nil
	case "-a com.apple/000.patchd -f -":
		f.regras = stdin
		return "pfctl: Use of -f option, could result in flushing of rules\n", nil
	case "-E":
		f.n++
		f.fichas = append(f.fichas, fmt.Sprint(1000+f.n))
		return alt + fmt.Sprintf("pf enabled\nToken : %d\n", 1000+f.n), nil
	case "-F states":
		return alt + "states cleared\n", nil
	case "-a com.apple/000.patchd -F rules":
		f.regras = ""
		return alt + "rules cleared\n", nil
	case "-s info":
		if len(f.fichas) == 0 {
			return alt + "Status: Disabled                              Debug: Urgent\n", nil
		}
		return alt + "Status: Enabled for 0 days 00:00:12           Debug: Urgent\n", nil
	case "-a com.apple/000.patchd -sr":
		return alt + f.regras, nil
	case "-a com.apple/000.patchd -vsr":
		out := alt
		for l := range strings.Lines(f.regras) {
			n := 7
			if strings.HasPrefix(l, "block return out") {
				n = f.barrados
			}
			out += l + fmt.Sprintf("  [ Evaluations: 90        Packets: %-9d Bytes: 0           States: 0     ]\n", n)
		}
		return out, nil
	}
	if ficha, ok := strings.CutPrefix(cmd, "-X "); ok {
		if !slices.Contains(f.fichas, ficha) {
			return "pfctl: DIOCSTOPREF: Invalid argument\n", errors.New("exit status 1")
		}
		f.fichas = slices.DeleteFunc(f.fichas, func(s string) bool { return s == ficha })
		return alt + "pf disabled\n", nil
	}
	f.t.Fatalf("pfctl inesperado: %q", cmd)
	return "", nil
}

func TestRegrasDoPf(t *testing.T) {
	got := pfRules(Plan{Servers: []netip.AddrPort{ap("192.0.2.10:8443"), ap("[2001:db8::10]:443")}, DNS: []netip.Addr{netip.MustParseAddr("192.0.2.53"), netip.MustParseAddr("2001:db8::53")}})
	const quer = `pass quick on lo0 all
pass out quick inet proto tcp from any to 192.0.2.10 port = 8443 flags any keep state
pass out quick inet6 proto tcp from any to 2001:db8::10 port = 443 flags any keep state
pass out quick inet proto { udp tcp } from any to 192.0.2.53 port = 53 keep state
pass out quick inet6 proto { udp tcp } from any to 2001:db8::53 port = 53 keep state
pass out quick proto udp from any port = 68 to any port = 67 keep state
pass in quick proto udp from any port = 67 to any port = 68 keep state
pass out quick proto udp from any port = 546 to any port = 547 keep state
pass in quick proto udp from any port = 547 to any port = 546 keep state
pass quick inet proto icmp all
pass quick inet6 proto ipv6-icmp all
block return out quick all
block drop in quick all
`
	if got != quer {
		t.Errorf("regras:\n%s", got)
	}
}

func TestPf(t *testing.T) {
	ctx := t.Context()
	f := &pfFalso{t: t}
	fw := pfFirewall{run: f.run}
	um, dois := Plan{Servers: []netip.AddrPort{ap("192.0.2.10:8443")}}, Plan{Servers: []netip.AddrPort{ap("192.0.2.11:8443")}}
	if why := fw.Refusal(); why != "" || fw.Active(ctx) {
		t.Fatalf("antes: %q %v", why, fw.Active(ctx))
	}
	undo, err := fw.Apply(ctx, um)
	if err != nil || !slices.Equal(undo, []string{"pf 1001"}) || !fw.Active(ctx) || !strings.Contains(f.regras, "192.0.2.10") {
		t.Fatalf("isolar: %q %v", undo, err)
	}
	if !slices.Contains(f.comandos, "-F states") {
		t.Error("as conexões abertas antes continuariam")
	}
	// Trocar o que é permitido não pede outra ficha: ela sobraria, e o pf nunca desligaria.
	if mais, err := fw.Apply(ctx, dois); err != nil || len(mais) != 0 || f.n != 1 || strings.Contains(f.regras, "192.0.2.10 ") {
		t.Errorf("trocar: %q %v; %d fichas", mais, err, f.n)
	}
	// O reinício leva as regras e as fichas; o agente repõe, com uma nova.
	f.regras, f.fichas = "", nil
	if fw.Active(ctx) {
		t.Error("depois do reinício, nada vale")
	}
	mais, err := fw.Apply(ctx, dois)
	if err != nil || !slices.Equal(mais, []string{"pf 1002"}) {
		t.Errorf("repor: %q %v", mais, err)
	}
	// Alguém esvaziou o trecho, ou desligou o pf: não vale.
	regras := f.regras
	if f.regras = ""; fw.Active(ctx) {
		t.Error("sem regras, e ativo")
	}
	if f.regras, f.fichas = regras, nil; fw.Active(ctx) {
		t.Error("com o pf desligado, e ativo")
	}
	f.fichas = []string{"1002", "de-outro-programa"}
	if err := fw.Remove(ctx, append(undo, append(mais, "regra de outro sistema")...)); err != nil || fw.Active(ctx) || f.regras != "" || !slices.Equal(f.fichas, []string{"de-outro-programa"}) {
		t.Errorf("soltar: %v; ficaram as fichas %q", err, f.fichas)
	}
	if slices.ContainsFunc(f.comandos, func(c string) bool { return strings.HasPrefix(c, "-X ") && !strings.HasPrefix(c, "-X 100") }) {
		t.Errorf("devolveu o que não é uma ficha: %q", f.comandos)
	}
	f.trocadas = true
	if why := fw.Refusal(); !strings.Contains(why, "foram trocadas") {
		t.Errorf("o trecho não seria lido, e o agente aceitou: %q", why)
	}
}

func TestPfQueFalha(t *testing.T) {
	for falha, diz := range map[string]string{"-a com.apple/000.patchd -f": "criar as regras", "-E": "ligar o pf", "-F states": "fechar as conexões"} {
		f := &pfFalso{t: t, falha: falha}
		undo, err := pfFirewall{run: f.run}.Apply(t.Context(), Plan{Servers: []netip.AddrPort{ap("192.0.2.10:8443")}})
		if err == nil || !strings.Contains(err.Error(), diz) {
			t.Errorf("%s: %v", falha, err)
		}
		if falha == "-F states" && len(undo) != 1 {
			t.Errorf("a ficha se perdeu: %q", undo)
		}
	}
	// O macOS responde que sim, e o pf continua desligado.
	f := &pfFalso{t: t}
	fw := pfFirewall{run: func(ctx context.Context, stdin string, args ...string) (string, error) {
		if args[0] == "-E" {
			return "", nil
		}
		return f.run(ctx, stdin, args...)
	}}
	if _, err := fw.Apply(t.Context(), Plan{}); err == nil || !strings.Contains(err.Error(), "não estão valendo") {
		t.Errorf("%v", err)
	}
	f = &pfFalso{t: t, falha: "-a com.apple/000.patchd -F"}
	if err := (pfFirewall{run: f.run}).Remove(t.Context(), nil); err == nil {
		t.Error("não soltou, e disse que sim")
	}
	f = &pfFalso{t: t, falha: "-sr"}
	if why := (pfFirewall{run: f.run}).Refusal(); why == "" {
		t.Error("sem ler as regras, não dá para saber")
	}
}

// A prova é a conta da regra: sobe quando a tentativa é barrada.
func TestProvaDoPf(t *testing.T) {
	servidor := ap("192.0.2.10:8443")
	for nome, c := range map[string]struct {
		barra   func(addr string) bool
		sem     bool // não há regra nenhuma
		quer    bool
		tentou  int
		tentada string
	}{
		"barra na primeira":     {func(a string) bool { return a == "192.0.2.1:443" }, false, true, 1, "192.0.2.1:443"},
		"sem rota, no servidor": {func(a string) bool { return a == "192.0.2.10:9" }, false, true, 2, "192.0.2.10:9"},
		"não barra":             {func(string) bool { return false }, false, false, 2, "192.0.2.10:9"},
		"sem as regras":         {func(string) bool { return true }, true, false, 0, ""},
	} {
		f := &pfFalso{t: t, barrados: 40}
		if !c.sem {
			f.regras = pfRules(Plan{})
		}
		var tentadas []string
		got := pfFirewall{run: f.run}.Proven(t.Context(), servidor, func(_ context.Context, addr string) {
			tentadas = append(tentadas, addr)
			if c.barra(addr) {
				f.barrados++
			}
		})
		if got != c.quer || len(tentadas) != c.tentou || c.tentou > 0 && tentadas[c.tentou-1] != c.tentada {
			t.Errorf("%s: %v, tentou %q", nome, got, tentadas)
		}
	}
}

// O ciclo inteiro com o pf: isolar, o Mac reiniciar no meio, soltar no fim do prazo, sem deixar ficha para trás.
func TestIsolarUmMac(t *testing.T) {
	f := &pfFalso{t: t}
	dir, agora := t.TempDir(), time.Now()
	liga := func() *Isolator {
		i := newIsolator(pfFirewall{run: f.run}, dir, func(string, ...any) {})
		i.now = func() time.Time { return agora }
		i.Addrs = func() []string { return []string{"192.0.2.10:8443"} }
		i.DNS = func() []string { return []string{"192.0.2.53"} }
		i.local = func() []netip.Addr { return nil }
		i.blocked = func(context.Context, netip.AddrPort) bool { return true }
		return i
	}
	i := liga()
	if !i.Able() {
		t.Fatal("o Mac não anuncia o isolamento")
	}
	parado, cancela := context.WithCancel(t.Context())
	cancela() // a tentativa de sair desiste na hora: aqui só importa quem prova
	f.regras = pfRules(Plan{})
	newIsolator(pfFirewall{run: f.run}, t.TempDir(), func(string, ...any) {}).blocked(parado, ap("192.0.2.10:8443"))
	if !slices.Contains(f.comandos, "-a com.apple/000.patchd -vsr") {
		t.Error("no Mac, a prova é a conta da regra")
	}
	f.regras = ""
	d, err := i.Do(t.Context(), 7, jobs.IsolateParams{Until: agora.Add(4 * time.Hour)})
	if err != nil || i.Report() == nil || !strings.HasPrefix(d, "isolado da rede") {
		t.Fatalf("%q %v", d, err)
	}
	f.regras, f.fichas = "", nil // reiniciou
	i = liga()
	if i.Tick(t.Context()) || !i.fw.Active(t.Context()) {
		t.Error("o agente não repôs as regras na partida")
	}
	agora = agora.Add(5 * time.Hour)
	i = liga()
	if !i.Tick(t.Context()) || i.Report() != nil || f.regras != "" || len(f.fichas) != 0 {
		t.Errorf("no fim do prazo: %+v, regras %q, fichas %q", i.Report(), f.regras, f.fichas)
	}
}
