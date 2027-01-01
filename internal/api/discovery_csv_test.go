package api_test

import (
	"context"
	"encoding/csv"
	"fmt"
	"html"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func TestDiscoveryCSV(t *testing.T) {
	var probes atomic.Int64
	h, st, _ := ambientePaginas(t, api.WithNetDial(func(context.Context, netip.Addr, int) bool {
		probes.Add(1)
		return false
	}))
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	scanAt := now.Add(-time.Hour)
	var hosts []store.DiscoveryHost
	for i := 1; i <= 125; i++ {
		hosts = append(hosts, store.DiscoveryHost{IP: fmt.Sprintf("192.0.2.%d", i), Hostname: fmt.Sprintf("estacao-%03d", i), OSGuess: "windows", Ports: "445"})
	}
	hosts[0].Hostname = "=1+1"
	hosts[1].Hostname = `Estação; "ação"`
	if _, err := st.ReplaceDiscoveryHosts(ctx, hosts, store.DiscoveryRun{StartedAt: scanAt, FinishedAt: &scanAt, Alive: len(hosts), WithoutAgent: len(hosts)}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"known", "reporter"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, CollectedAt: now, OS: protocol.OSInfo{Family: "windows", Hostname: id}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.SaveHostState(ctx, "known", &protocol.MachineState{CollectedAt: now, Interfaces: []protocol.NetInterface{{Name: "eth0", Up: true, IPv4: []string{"192.0.2.125/24"}}}}, "198.51.100.8"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHostState(ctx, "reporter", &protocol.MachineState{CollectedAt: now, Neighbors: []protocol.Neighbor{
		{IP: "192.0.2.10", Name: "new-name", MAC: "aa:bb:cc:dd:ee:10", Ports: []int{445}, Source: protocol.NeighborARP, SeenAt: now},
		{IP: "203.0.113.10", Name: "agent-only", Source: protocol.NeighborARP, SeenAt: now},
	}}, "198.51.100.9"); err != nil {
		t.Fatal(err)
	}
	const path = "/painel/descoberta.csv"
	for _, tc := range []struct {
		session string
		status  int
	}{
		{"", http.StatusSeeOther},
		{sessaoTeste, http.StatusForbidden},
	} {
		r := pagina(h, "GET", path, tc.session, nil)
		if r.Code != tc.status || r.Header().Get("Content-Disposition") != "" {
			t.Fatalf("unauthorized CSV: %d %v", r.Code, r.Header())
		}
	}
	read := func(query string) [][]string {
		t.Helper()
		r := pagina(h, "GET", path+query, sessaoAdmin, nil)
		if r.Code != http.StatusOK || r.Header().Get("Content-Type") != "text/csv; charset=utf-8" || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("X-Content-Type-Options") != "nosniff" || !strings.HasPrefix(r.Header().Get("Content-Disposition"), `attachment; filename="patchd-descoberta-`) || !strings.HasPrefix(r.Body.String(), export.BOM) {
			t.Fatalf("CSV response: %d %v", r.Code, r.Header())
		}
		reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(r.Body.String(), export.BOM)))
		reader.Comma = ';'
		rows, err := reader.ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		return rows
	}
	rows := read("?pagina=2")
	if len(rows) != 126 || len(rows[0]) != 20 || rows[0][17] != "situacao" || rows[0][13] != "fabricante" || rows[0][16] != "etiqueta" || rows[1][0] != "192.0.2.1" || rows[1][1] != "'=1+1" || rows[2][1] != hosts[1].Hostname || rows[len(rows)-1][0] != "203.0.113.10" {
		t.Fatalf("pagination, order or CSV escaping: %d records, first %v", len(rows), rows[1])
	}
	seen := map[string]bool{}
	for _, row := range rows[1:] {
		if seen[row[0]] || row[0] == "192.0.2.125" {
			t.Fatalf("duplicate or enrolled address exported: %v", row)
		}
		seen[row[0]] = true
		if row[0] == "192.0.2.10" && (row[1] != "new-name" || row[2] != "aa:bb:cc:dd:ee:10" || row[6] != "Servidor + agentes" || row[7] != export.When(scanAt) || row[8] != export.When(now) || row[9] != "tabela ARP" || row[10] != "reporter" || row[11] != "reporter" || row[12] != "false") {
			t.Fatalf("source evidence lost: %v", row)
		}
		if row[0] == "203.0.113.10" && (row[4] != "Não identificado" || row[5] != "" || row[7] != "" || row[8] != export.When(now) || row[15] != "true") {
			t.Fatalf("unknown attributes or missing dates invented: %v", row)
		}
	}
	for _, tc := range []struct {
		query string
		count int
	}{
		{"?origem=ambos", 1},
		{"?origem=agentes", 1},
		{"?origem=servidor", 123},
		{"?rede=203.0.113.0/24", 1},
		{"?q=REPORTER", 2},
		{"?q=aa:bb:cc:dd:ee:10", 1},
		{"?q=no-results", 0},
	} {
		if got := read(tc.query); len(got) != tc.count+1 {
			t.Errorf("%s: %d data rows, want %d", tc.query, len(got)-1, tc.count)
		}
	}
	rows = read("?ordem=recente&pagina=3")
	if len(rows) != 126 || rows[1][0] != "192.0.2.10" || rows[2][0] != "203.0.113.10" {
		t.Fatal("export does not preserve ordering across all pages")
	}
	for _, network := range []string{"invalid", "::/0"} {
		r := pagina(h, "GET", path+"?rede="+url.QueryEscape(network), sessaoAdmin, nil)
		if r.Code != http.StatusBadRequest || r.Header().Get("Content-Disposition") != "" {
			t.Fatalf("invalid network produced download: %d", r.Code)
		}
	}
	// The button retains active filters and sorting, but omits the current page.
	query := url.Values{"q": {hosts[1].Hostname}, "origem": {"servidor"}, "rede": {"192.0.2.0/24"}, "ordem": {"nome"}, "pagina": {"2"}}
	body := pagina(h, "GET", "/painel/descoberta?"+query.Encode(), sessaoAdmin, nil).Body.String()
	match := regexp.MustCompile(`href="(/painel/descoberta\.csv\?[^"]+)"`).FindStringSubmatch(body)
	if len(match) != 2 || !strings.Contains(body, "Exportar CSV (1)") {
		t.Fatal("export button missing")
	}
	link, err := url.Parse(html.UnescapeString(match[1]))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"q", "origem", "rede", "ordem"} {
		if link.Query().Get(key) != query.Get(key) {
			t.Errorf("button lost %s", key)
		}
	}
	if link.Query().Has("pagina") || len(read("?"+link.RawQuery)) != 2 {
		t.Fatal("button exported only the page or lost filters")
	}
	events, err := st.AuditEvents(ctx, store.AuditFilter{Action: "exportar.csv"})
	if err != nil || len(events) == 0 {
		t.Fatalf("missing export audit: %v", err)
	}
	for _, event := range events {
		if event.Username == "" || event.Target != path {
			t.Fatalf("export audit lost authenticated actor: %+v", event)
		}
	}
	if probes.Load() != 0 {
		t.Fatal("export initiated a network scan")
	}
	if installs, err := st.DiscoveryInstalls(ctx); err != nil || len(installs) != 0 {
		t.Fatalf("export initiated installation: %+v %v", installs, err)
	}
}
