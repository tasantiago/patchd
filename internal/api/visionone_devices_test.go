package api

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
)

func TestVisionOneProtectionEvidence(t *testing.T) {
	now := time.Now().UTC()
	old := now.Add(-72 * time.Hour)
	policy := shield.AntivirusServices{Windows: []string{"iVPAgent", "TMBMServer", "TMiACAgentSvc"}}
	c := visionone.DefaultConfig()
	c.Enabled = true
	c.LastSync = &now
	c.Status.Endpoints.OK = true
	ep := visionone.EndpointRow{AgentGUID: "g1", EPPStatus: "on", EPPVersion: "14.0"}
	active := &protocol.RunningServices{Family: "windows", Names: []string{"ivpagent", "TMBMServer", "TMiACAgentSvc"}}
	missing := &protocol.RunningServices{Family: "windows", Names: []string{"iVPAgent"}}
	for _, tc := range []struct {
		name, status             string
		endpoints                []visionone.EndpointRow
		services                 *protocol.RunningServices
		at                       *time.Time
		stopped, noAV, unmatched bool
	}{
		{name: "on", status: "ativo", endpoints: []visionone.EndpointRow{ep}},
		{name: "sensor only", status: "sem_protecao", endpoints: []visionone.EndpointRow{{AgentGUID: "g1", EDRStatus: "enabled"}}, noAV: true},
		{name: "off is not stopped", status: "desconectado", endpoints: []visionone.EndpointRow{{AgentGUID: "g1", EPPStatus: "off", EPPVersion: "14.0"}}},
		{name: "stopped with local evidence", status: "parado", endpoints: []visionone.EndpointRow{ep}, services: missing, at: &now, stopped: true},
		{name: "old local evidence", status: "ativo", endpoints: []visionone.EndpointRow{ep}, services: missing, at: &old},
		{name: "off but services running", status: "ativo", endpoints: []visionone.EndpointRow{{AgentGUID: "g1", EPPStatus: "off", EPPVersion: "14.0"}}, services: active, at: &now},
		{name: "unmatched is not absent", status: "sem_vinculo", unmatched: true},
		{name: "ambiguous remote records", status: "desconhecido", endpoints: []visionone.EndpointRow{ep, ep}},
		{name: "unknown remote state", status: "desconhecido", endpoints: []visionone.EndpointRow{{AgentGUID: "g1", EPPStatus: "unknown", EPPVersion: "14.0"}}},
		{name: "unknown is not installation proof", status: "desconhecido", endpoints: []visionone.EndpointRow{{AgentGUID: "g1", EPPStatus: "unknown"}}, services: missing, at: &now},
		{name: "component evidence is not absent protection", status: "desconhecido", endpoints: []visionone.EndpointRow{{AgentGUID: "g1", EPPComponent: "latestVersion"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := v1Device{InPatchD: true, Endpoints: tc.endpoints, Services: tc.services, ServicesAt: tc.at}
			classifyV1Device(&r, policy, c, now)
			if r.Status != tc.status || r.Stopped != tc.stopped || r.NoProtection != tc.noAV || r.Unmatched != tc.unmatched {
				t.Fatalf("%+v", r)
			}
		})
	}
	c.Status.Endpoints.OK = false
	for _, endpoints := range [][]visionone.EndpointRow{nil, {ep}, {{AgentGUID: "sensor"}}} {
		r := v1Device{InPatchD: true, Endpoints: endpoints}
		classifyV1Device(&r, policy, c, now)
		if r.Status != "desconhecido" || r.Unmatched || r.NoProtection || r.Stopped {
			t.Fatalf("failed sync made current assertion: %+v", r)
		}
	}
}

func TestVisionOneDeviceCohortAndRisk(t *testing.T) {
	machines := []equip{{ID: "one", Name: "Financeiro", IP: "10.0.0.1", Asset: store.AssetLocation{Building: "PREDIO SEDE"}}, {ID: "two", Name: "RH", Asset: store.AssetLocation{Building: "FORUM GERAL"}}}
	rows := buildV1Devices(machines, []visionone.EndpointRow{{AgentGUID: "g1", MachineID: "one"}, {AgentGUID: "g2", MachineID: "one"}, {AgentGUID: "outside", Name: "Trend externo"}},
		[]visionone.RiskRow{{DeviceID: "d1", MachineID: "one", Score: 75}, {DeviceID: "d2", MachineID: "one", Score: 90}, {DeviceID: "d3", DeviceName: "Só ASRM", Score: 60}},
		[]store.VisionOneDeviceFindings{{MachineID: "one", CVEs: 4, Open: 3, High: 2}, {DeviceID: "d3", Name: "Só ASRM", CVEs: 2, Open: 2}})
	if len(rows) != 4 {
		t.Fatalf("canonical identity duplicated: %+v", rows)
	}
	q := parseV1DeviceQuery(url.Values{})
	selected := selectV1Devices(rows, q)
	if len(selected) != 2 || selected[0].MachineID != "one" || selected[0].Risk != 90 || selected[0].CVEs != 4 || selected[1].HasRisk {
		t.Fatalf("risk or canonical counting: %+v", selected)
	}
	q.Scope = "trend"
	selected = selectV1Devices(rows, q)
	if len(selected) != 2 || selected[0].Name != "Só ASRM" || selected[0].Open != 2 {
		t.Fatalf("external ASRM identity: %+v", selected)
	}
	q.Scope = "todas"
	q.Building = "sede"
	q.Q = "financeiro"
	selected = selectV1Devices(rows, q)
	if len(selected) != 1 || selected[0].MachineID != "one" {
		t.Fatal(selected)
	}
	q.Machine = "two"
	if len(selectV1Devices(rows, q)) != 0 {
		t.Fatal("exact device filter ignored")
	}
	q = parseV1DeviceQuery(url.Values{"pagina": {"999999999999999999999"}, "predio": {strings.Repeat("p", 300)}, "q": {strings.Repeat("x", 300)}, "situacao": {"invalid"}, "origem": {"invalid"}})
	if q.Page != 1 || len(q.Building) > 200 || q.State != "" || q.Scope != "patchd" || len(q.Q) > 100 {
		t.Fatalf("unbounded query: %+v", q)
	}
	q.Q = "<script>&"
	q.State = "parado"
	q.Page = 50
	u, err := url.Parse(q.href("/painel/visionone/equipamentos.csv", 1))
	if err != nil || u.Query().Get("q") != q.Q || u.Query().Get("situacao") != "parado" || u.Query().Has("pagina") {
		t.Fatal(u, err)
	}
}
