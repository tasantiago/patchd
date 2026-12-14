package api_test

import (
	"context"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestDiscoveryHubNavigationAndReadOnlyGET(t *testing.T) {
	var probes atomic.Int64
	h, st, _ := ambientePaginas(t, api.WithNetDial(func(context.Context, netip.Addr, int) bool {
		probes.Add(1)
		return false
	}))
	ctx := context.Background()
	now := time.Now().UTC()
	scanAt := now.Add(-time.Hour)
	if _, err := st.ReplaceDiscoveryHosts(ctx, []store.DiscoveryHost{
		{IP: "192.0.2.10", Hostname: "from-server", Ports: "445", OSGuess: "windows", FirstSeenAt: scanAt, LastSeenAt: scanAt},
		{IP: "198.51.100.200", Hostname: "<script>alert(1)</script>", FirstSeenAt: scanAt, LastSeenAt: scanAt},
	}, store.DiscoveryRun{StartedAt: scanAt, FinishedAt: &scanAt, Alive: 2, WithoutAgent: 2}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveInventory(ctx, "reporter", protocol.InventoryReport{SchemaVersion: 1, Hash: "reporter", CollectedAt: now, OS: protocol.OSInfo{Family: "windows", Hostname: "reporter"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHostState(ctx, "reporter", &protocol.MachineState{CollectedAt: now, Neighbors: []protocol.Neighbor{
		{IP: "192.0.2.10", Name: "newest-name", MAC: "aa:bb:cc:dd:ee:10", Ports: []int{445}, Source: protocol.NeighborARP, SeenAt: now},
		{IP: "203.0.113.10", Name: "extra-node", Source: protocol.NeighborARP, SeenAt: now},
	}}, "198.51.100.9"); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/painel/descoberta", "/painel/descoberta?aba=agentes", "/painel/descoberta?aba=servidor", "/painel/descoberta?aba=instalacao"} {
		r := pagina(h, "GET", path, sessaoAdmin, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", path, r.Code, r.Body)
		}
		for _, label := range []string{"Visão consolidada", "Redes dos agentes", "Faixas e varredura", "Instalação e resultados"} {
			if !strings.Contains(r.Body.String(), label) {
				t.Errorf("%s missing %s", path, label)
			}
		}
		if r := pagina(h, "GET", path, sessaoTeste, nil); r.Code != http.StatusForbidden {
			t.Errorf("reader accessed %s: %d", path, r.Code)
		}
	}
	body := pagina(h, "GET", "/painel/descoberta", sessaoAdmin, nil).Body.String()
	if strings.Count(body, "<code>192.0.2.10</code>") != 1 || !strings.Contains(body, "newest-name") || !strings.Contains(body, "Servidor + agentes") || strings.Contains(body, "<script>alert(1)</script>") || !strings.Contains(body, "&lt;script&gt;") {
		t.Fatalf("consolidation or escaping failed: duplicate count=%d, newest name=%t, both sources=%t, escaped=%t", strings.Count(body, "<code>192.0.2.10</code>"), strings.Contains(body, "newest-name"), strings.Contains(body, "Servidor + agentes"), strings.Contains(body, "&lt;script&gt;"))
	}
	if strings.Contains(body, "<h2>Faixas de busca</h2>") || strings.Contains(body, "<h2>Vizinhos vistos pelos agentes</h2>") || strings.Contains(body, "<h2>Instalação automática do agente Windows</h2>") {
		t.Fatal("overview repeats the separate management tables")
	}
	if b := pagina(h, "GET", "/painel/descoberta?origem=agentes", sessaoAdmin, nil).Body.String(); strings.Contains(b, "<code>192.0.2.10</code>") || !strings.Contains(b, "<code>203.0.113.10</code>") {
		t.Fatal("source filter was not applied")
	}
	if b := pagina(h, "GET", "/painel/descoberta?rede=invalid", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "Informe uma rede IPv4") || strings.Contains(b, "<code>192.0.2.10</code>") {
		t.Fatal("invalid filter silently broadened results")
	}
	// Newly enrolled inventory is considered immediately, without another scan.
	if _, err := st.SaveInventory(ctx, "new-agent", protocol.InventoryReport{SchemaVersion: 1, Hash: "new-agent", CollectedAt: now, OS: protocol.OSInfo{Family: "windows", Hostname: "newest-name"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHostState(ctx, "new-agent", &protocol.MachineState{CollectedAt: now, Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, IPv4: []string{"192.0.2.10/24"}}}}, "198.51.100.8"); err != nil {
		t.Fatal(err)
	}
	if b := pagina(h, "GET", "/painel/descoberta", sessaoAdmin, nil).Body.String(); strings.Contains(b, "<code>192.0.2.10</code>") {
		t.Fatal("newly enrolled machine remains in unknown addresses")
	}
	if probes.Load() != 0 {
		t.Fatal("GET initiated a network probe")
	}
	if installs, err := st.DiscoveryInstalls(ctx); err != nil || len(installs) != 0 {
		t.Fatalf("GET initiated an installation: %+v %v", installs, err)
	}
	if audit, err := st.AuditEvents(ctx, store.AuditFilter{Action: "vizinhos.varrer"}); err != nil || len(audit) != 0 {
		t.Fatalf("GET dispatched a neighbor sweep: %+v %v", audit, err)
	}
}

func TestDiscoveryCredentialReturnsToHub(t *testing.T) {
	h, _, _ := ambientePaginas(t, api.WithDiscoveryKey(make([]byte, 32)))
	for _, tc := range []struct{ from, want string }{
		{"descoberta", "/painel/descoberta?aba=instalacao"},
		{"https://untrusted.example", "/painel/configuracao?aba=descoberta"},
	} {
		r := pagina(h, "POST", "/painel/configuracao/descoberta", sessaoAdmin, url.Values{"usuario": {"LAB\\deploy"}, "senha": {"test-only"}, "voltar": {tc.from}})
		if r.Code != http.StatusSeeOther || r.Header().Get("Location") != tc.want {
			t.Fatalf("return %q: %d %s", tc.from, r.Code, r.Header().Get("Location"))
		}
	}
}
