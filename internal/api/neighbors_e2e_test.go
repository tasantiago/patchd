package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/settings"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/vizinhos"
)

// De ponta a ponta: o vigia de verdade do agente (com uma rede falsa), o cliente de verdade e
// o servidor: o check-in liga, o vigia lê a tabela ARP e sonda, o estado leva os vizinhos, e
// a Descoberta mostra o que não tem agente. Com PATCHD_VIZINHOS_NAVEGADOR apontando um script
// do Playwright, o Chromium abre a página (e tira a foto, se o script quiser).
func TestVizinhosDePontaAPonta(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	pass := func(v string) (string, error) { return v, nil }
	params := settings.New([]settings.Def{{Key: api.NeighborsKey, Group: "Agentes", Label: "Vizinhos", Check: pass}},
		func(string) (string, bool) { return "", false }, store.NewMemory(), slog.New(slog.NewTextHandler(io.Discard, nil)))
	_, _ = params.Apply(ctx, map[string]string{api.NeighborsKey: "1"}, "admin")
	h, st, _ := ambientePaginas(t, api.WithSettings(params))
	srv := httptest.NewServer(h)
	defer srv.Close()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	_, _ = st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1)
	maq := registra(t, h, tok)

	w := vizinhos.New()
	w.Nets = func() []vizinhos.Net {
		return []vizinhos.Net{{Self: netip.MustParseAddr("198.51.100.10"), Prefix: netip.MustParsePrefix("198.51.100.10/24")}}
	}
	w.ARP = func(context.Context) ([]vizinhos.Entry, error) {
		return []vizinhos.Entry{{IP: netip.MustParseAddr("198.51.100.30"), MAC: "aa:aa:aa:aa:aa:30"},
			{IP: netip.MustParseAddr("198.51.100.40"), MAC: "aa:aa:aa:aa:aa:40"}}, nil
	}
	w.Dial = func(_ context.Context, ip netip.Addr, port int) bool {
		return ip.String() == "198.51.100.30" && port == 445
	}
	w.Lookup = func(_ context.Context, ip netip.Addr) string {
		if ip.String() == "198.51.100.30" {
			return "pc-sala-12.exemplo.local."
		}
		return ""
	}
	cli := agent.NewClient(srv.URL, maq.Credential, "v-teste")
	cli.Capabilities = append(cli.Capabilities, protocol.CapabilityNeighbors)
	state := func() *protocol.MachineState {
		return &protocol.MachineState{CollectedAt: time.Now().UTC(), Interfaces: []protocol.NetInterface{}, Disks: []protocol.Disk{}, Neighbors: w.Report()}
	}
	resp, err := cli.CheckIn(ctx, "", state())
	if err != nil || !resp.Neighbors {
		t.Fatalf("check-in: %+v %v", resp, err)
	}
	w.SetEnabled(ctx, resp.Neighbors)
	for i := 0; i < 200 && len(w.Report()) < 2; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := cli.CheckIn(ctx, "", state()); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/painel/descoberta?aba=agentes", nil)
	req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	pg := string(b)
	for _, quer := range []string{"198.51.100.0/24", "2 sem agente", "<code>198.51.100.30</code>", "pc-sala-12.exemplo.local", "<code>aa:aa:aa:aa:aa:40</code>", "(tabela ARP)"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("descoberta: faltou %q", quer)
		}
	}
	if script := os.Getenv("PATCHD_VIZINHOS_NAVEGADOR"); script != "" {
		out, err := exec.CommandContext(ctx, "node", script, srv.URL+"/painel/descoberta?aba=agentes#vizinhos", sessaoAdmin).CombinedOutput() // #nosec G204 -- teste local, script informado por quem roda
		if err != nil {
			t.Fatalf("navegador: %v\n%s", err, out)
		}
		t.Logf("navegador: %s", strings.TrimSpace(string(out)))
	}
}
