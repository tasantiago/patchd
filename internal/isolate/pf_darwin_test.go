package isolate

import (
	"context"
	"net"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/diag"
)

// O pf de verdade. Corta a rede do Mac por alguns segundos: só num descartável.
func TestPfDeVerdade(t *testing.T) {
	if os.Geteuid() != 0 || os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("precisa de root e de um Mac descartável (PATCHD_TEST_CORRECOES=1)")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Minute)
	defer cancel()
	fw := newFirewall().(pfFirewall)
	const dentro, fora = "1.1.1.1:443", "8.8.8.8:443"
	passa := func(addr string) bool {
		c, err := net.DialTimeout("tcp", addr, 3*time.Second)
		if err == nil {
			_ = c.Close()
		}
		return err == nil
	}
	if !passa(dentro) || !passa(fora) {
		t.Skip("sem saída para a internet: não há o que cortar")
	}
	info := func() string {
		out, err := pfctl(ctx, "", "-s", "info")
		if err != nil {
			t.Fatal(err)
		}
		for l := range strings.Lines(out) {
			if strings.HasPrefix(l, "Status: ") {
				return strings.Fields(l)[1]
			}
		}
		return ""
	}
	antes := info()
	prova := func() bool {
		return fw.Proven(ctx, ap(dentro), func(ctx context.Context, addr string) { tryOut(ctx, addr) })
	}
	if why := fw.Refusal(); why != "" || fw.Active(ctx) || prova() {
		t.Fatalf("antes de isolar: recusa %q, ativo %v", why, fw.Active(ctx))
	}
	velha, err := net.DialTimeout("tcp", fora, 3*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer velha.Close()
	plano := Plan{Servers: []netip.AddrPort{ap(dentro)}}
	for _, d := range diag.DNSServers() {
		if a, err := netip.ParseAddr(d); err == nil {
			plano.DNS = append(plano.DNS, a)
		}
	}
	if plano = plano.Normalize(); len(plano.DNS) == 0 {
		t.Fatal("nenhum servidor de DNS neste Mac: o isolamento cortaria o DNS junto")
	}
	undo, err := fw.Apply(ctx, plano)
	t.Cleanup(func() { _ = fw.Remove(context.Background(), undo) })
	inicio := time.Now()
	if err != nil {
		t.Fatal(err)
	}
	if !passa(dentro) {
		t.Error("o servidor ficou fora do alcance")
	}
	if passa(fora) {
		t.Error("ainda fala para fora")
	}
	if !prova() {
		out, _ := pfctl(ctx, "", "-a", pfAnchor, "-vsr")
		t.Errorf("a prova não viu o bloqueio:\n%s", out)
	}
	// O nome que este Mac já perguntou estaria na memória dele, e o DNS barrado não apareceria.
	for _, c := range [][]string{{"/usr/bin/dscacheutil", "-flushcache"}, {"/usr/bin/killall", "-HUP", "mDNSResponder"}} {
		if out, err := exec.Command(c[0], c[1:]...).CombinedOutput(); err != nil {
			t.Fatalf("esquecer os nomes: %v %s", err, out)
		}
	}
	if _, err := net.DefaultResolver.LookupNetIP(ctx, "ip", "github.com"); err != nil {
		out, _ := pfctl(ctx, "", "-a", pfAnchor, "-vsr")
		t.Errorf("o DNS parou (%v): %v\n%s", plano.DNS, err, out)
	}
	_ = velha.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := velha.Write([]byte("x")); err == nil {
		if n, err := velha.Read(make([]byte, 1)); err == nil || n > 0 {
			t.Error("a conexão de antes continua respondendo")
		}
	}
	if mais, err := fw.Apply(ctx, plano); err != nil || len(mais) != 0 {
		t.Errorf("repor: %q %v", mais, err)
	}
	if err := fw.Remove(ctx, undo); err != nil {
		t.Fatal(err)
	}
	t.Logf("isolado por %s; fichas %q; o pf estava %s e ficou %s", time.Since(inicio).Round(time.Millisecond), undo, antes, info())
	if fw.Active(ctx) || info() != antes || !passa(fora) {
		t.Errorf("não voltou à rede: ativo %v, pf %s", fw.Active(ctx), info())
	}
}
