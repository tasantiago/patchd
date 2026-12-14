package api

import (
	"fmt"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestConsolidatedDiscoveryPreservesSources(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	hosts := []hostRow{
		{IP: "192.0.2.10", Hostname: "old-name", OSLabel: "Windows", Ports: "445", LastSeen: "server-old", SeenAt: now.Add(-time.Hour), Hints: []hintRow{{Label: "old"}}},
		{IP: "192.0.2.2", Hostname: "server-only", OSLabel: "Linux/SSH", LastSeen: "server-now", SeenAt: now},
		{IP: "invalid"},
	}
	neighbors := &neighborsView{On: true, Machines: 2, Subnets: []neighborSubnet{{Rows: []neighborRow{
		{IP: "192.0.2.10", Name: "new-name", MAC: "aa:bb:cc:dd:ee:10", OSLabel: "—", Seen: "agent-now", SeenAt: now, Source: "tabela ARP", SeenBy: []neighborSeen{{ID: "b", Name: "Financeiro"}, {ID: "a", Name: "RH"}, {ID: "b", Name: "Financeiro"}}, Hints: []hintRow{{Label: "new"}}},
		{IP: "203.0.113.5", Name: "agent-only", Seen: "agent-old", SeenAt: now.Add(-time.Hour)},
	}}}}
	v := consolidateDiscovery(hosts, neighbors, nil)
	if v.Total != 3 || v.Both != 1 || v.Reporters != 2 || len(v.Networks) != 2 || len(v.Rows) != 3 || v.Rows[0].IP != "192.0.2.2" {
		t.Fatalf("wrong consolidation or numeric order: %+v", v)
	}
	row := v.Rows[1]
	if row.Source != "ambos" || row.Name != "new-name" || row.OSLabel != "—" || row.Ports != "" || row.ServerSeen != "server-old" || row.AgentSeen != "agent-now" || row.MAC == "" || len(row.SeenBy) != 2 || row.Hints[0].Label != "new" {
		t.Fatalf("lost evidence or reused stale attributes: %+v", row)
	}
	// A newer server observation must win without erasing agent provenance.
	hosts[0].SeenAt = now.Add(time.Hour)
	row = consolidateDiscovery(hosts, neighbors, nil).Rows[1]
	if row.Name != "old-name" || row.AgentSeen != "agent-now" || row.Hints[0].Label != "old" {
		t.Fatalf("newer server evidence ignored: %+v", row)
	}
	for _, tc := range []struct {
		query url.Values
		count int
	}{
		{url.Values{"origem": {"ambos"}}, 1},
		{url.Values{"origem": {"servidor"}}, 1},
		{url.Values{"origem": {"agentes"}}, 1},
		{url.Values{"q": {"FINANCEIRO"}}, 1},
		{url.Values{"q": {"aa:bb:cc:dd:ee:10"}}, 1},
		{url.Values{"rede": {"192.0.2.0/24"}}, 2},
		{url.Values{"rede": {"192.0.0.0/16"}, "origem": {"agentes"}}, 0},
		{url.Values{"q": {"missing"}}, 0},
	} {
		if got := consolidateDiscovery(hosts, neighbors, tc.query); got.Matched != tc.count || got.Total != 3 {
			t.Errorf("query %v: %+v", tc.query, got)
		}
	}
	for _, network := range []string{"invalid", "::/0", "192.0.2.0/99"} {
		if got := consolidateDiscovery(hosts, neighbors, url.Values{"rede": {network}}); got.Error == "" || got.Matched != 0 {
			t.Errorf("invalid network accepted: %+v", got)
		}
	}
	neighbors.On = false
	if got := consolidateDiscovery(nil, neighbors, nil); got.NeighborsOn || got.Total != 2 {
		t.Fatalf("disabled collection lost historical evidence: %+v", got)
	}
}

func TestConsolidatedDiscoveryPagination(t *testing.T) {
	var hosts []hostRow
	for i := 1; i <= 101; i++ {
		hosts = append(hosts, hostRow{IP: fmt.Sprintf("192.0.2.%d", i), Hostname: "sample", LastSeen: "now", SeenAt: time.Unix(int64(i), 0)})
	}
	v := consolidateDiscovery(hosts, nil, url.Values{"q": {"sample"}, "ordem": {"recente"}, "pagina": {"2"}})
	if len(v.filteredRows) != 101 || v.Total != 101 || v.Page != 2 || v.Pages != 3 || len(v.Rows) != 50 || v.From != 51 || v.To != 100 || v.Rows[0].IP != "192.0.2.51" || !strings.Contains(v.Next, "q=sample") || !strings.Contains(v.Previous, "ordem=recente") {
		t.Fatalf("pagination or filters lost: %+v", v)
	}
	for _, page := range []string{"-10", "9999999999999999999999999", "9999", "invalid"} {
		v := consolidateDiscovery(hosts, nil, url.Values{"pagina": {page}})
		if v.Page < 1 || v.Page > v.Pages || len(v.Rows) == 0 {
			t.Fatalf("page %q: %+v", page, v)
		}
	}
	v = consolidateDiscovery(nil, nil, nil)
	if v.Page != 1 || v.Pages != 1 || v.From != 0 || v.To != 0 || len(v.Rows) != 0 {
		t.Fatalf("empty pagination: %+v", v)
	}
	if discoveryTab(url.Values{"aba": {"invalid"}}) != "geral" || discoveryTab(url.Values{"aba": {"agentes"}}) != "agentes" {
		t.Fatal("tab normalization")
	}
}
