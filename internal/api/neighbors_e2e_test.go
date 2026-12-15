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
	"slices"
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
	// Espera a sondagem inteira (o nome e a porta do .30), não só a tabela ARP: os dois
	// vizinhos aparecem antes do nome, e num runner lento (macOS com -race) a página era lida
	// no meio.
	pronto := func() bool {
		rep := w.Report()
		i := slices.IndexFunc(rep, func(n protocol.Neighbor) bool { return n.IP == "198.51.100.30" })
		return len(rep) >= 2 && i >= 0 && rep[i].Name != "" && slices.Contains(rep[i].Ports, 445)
	}
	for i := 0; i < 1000 && !pronto(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !pronto() {
		t.Fatalf("a sondagem não terminou: %+v", w.Report())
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

// O tipo de ponta a ponta (docs/vizinhos.md, "O que é cada vizinho"): o check-in pede o
// detalhe, o vigia do agente sonda as portas novas e lê o que cada equipamento diz, o estado
// leva tudo, e a Descoberta mostra o AP 3Com, a impressora e o Windows, cada um com o tipo.
func TestTipoDePontaAPonta(t *testing.T) {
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

	addr := netip.MustParseAddr
	w := vizinhos.New()
	w.Nets = func() []vizinhos.Net {
		return []vizinhos.Net{{Self: addr("198.51.100.10"), Prefix: netip.MustParsePrefix("198.51.100.10/24")}}
	}
	w.ARP = func(context.Context) ([]vizinhos.Entry, error) {
		return []vizinhos.Entry{{IP: addr("198.51.100.50"), MAC: "00:50:04:aa:bb:cc"}, {IP: addr("198.51.100.60"), MAC: "f4:ce:46:00:00:60"},
			{IP: addr("198.51.100.20"), MAC: "f8:bc:12:00:00:20"}}, nil
	}
	open := map[string][]int{"198.51.100.50": {80, 23}, "198.51.100.60": {80, 9100}, "198.51.100.20": {135, 445}}
	w.Dial = func(_ context.Context, ip netip.Addr, port int) bool { return slices.Contains(open[ip.String()], port) }
	w.Lookup = func(context.Context, netip.Addr) string { return "" }
	w.Banner = func(_ context.Context, ip netip.Addr, port int) map[string]string {
		if ip.String() == "198.51.100.50" && port == 80 {
			return map[string]string{"http": "3Com Wireless 7760 Access Point"}
		}
		return nil
	}
	w.NetBIOS = func(_ context.Context, ip netip.Addr) string {
		if ip.String() == "198.51.100.20" {
			return "PC-EXEMPLO20"
		}
		return ""
	}
	w.MDNS = func(context.Context) map[netip.Addr]vizinhos.MDNSInfo {
		return map[netip.Addr]vizinhos.MDNSInfo{addr("198.51.100.60"): {Services: []string{"_ipp._tcp"}}}
	}
	cli := agent.NewClient(srv.URL, maq.Credential, "v-teste")
	cli.Capabilities = append(cli.Capabilities, protocol.CapabilityNeighbors)
	state := func() *protocol.MachineState {
		return &protocol.MachineState{CollectedAt: time.Now().UTC(), Interfaces: []protocol.NetInterface{}, Disks: []protocol.Disk{}, Neighbors: w.Report()}
	}
	resp, err := cli.CheckIn(ctx, "", state())
	if err != nil || !resp.Neighbors || !resp.NeighborDetail {
		t.Fatalf("check-in: %+v %v", resp, err)
	}
	w.SetDetail(resp.NeighborDetail)
	w.SetEnabled(ctx, resp.Neighbors)
	// Espera o detalhe dos três (o banner do AP, o mDNS da impressora e o NetBIOS do
	// Windows), não só o de um: cada um vem de uma sondagem.
	pronto := func() bool {
		got := map[string]bool{}
		for _, n := range w.Report() {
			if n.Detail == nil {
				continue
			}
			switch {
			case n.IP == "198.51.100.50" && n.Detail.Banners["http"] != "",
				n.IP == "198.51.100.60" && len(n.Detail.Services) > 0,
				n.IP == "198.51.100.20" && n.Detail.NetBIOS != "":
				got[n.IP] = true
			}
		}
		return len(got) == 3
	}
	for i := 0; i < 1000 && !pronto(); i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if !pronto() {
		t.Fatalf("a sondagem não terminou: %+v", w.Report())
	}
	if _, err := cli.CheckIn(ctx, "", state()); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/painel/descoberta?aba=geral", nil)
	req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: sessaoAdmin})
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	pg := string(b)
	for ip, quer := range map[string]string{"198.51.100.50": "Access point (Wi-Fi)", "198.51.100.60": "Impressora", "198.51.100.20": "Computador Windows"} {
		i := strings.Index(pg, "<code>"+ip+"</code>")
		if i < 0 {
			t.Fatalf("%s fora da Descoberta:\n%s", ip, pg)
		}
		if row := pg[i : i+strings.Index(pg[i:], "</tr>")]; !strings.Contains(row, quer) {
			t.Errorf("%s: faltou %q:\n%s", ip, quer, row)
		}
	}
	if !strings.Contains(pg, "1 computador(es) ou não identificado(s) · 2 impressora(s)") {
		t.Error("resumo sem a separação")
	}
}
