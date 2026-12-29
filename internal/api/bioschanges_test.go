package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
)

// TestMudancasNaBIOS (docs/bios-mudancas.md): o inventário novo é comparado com o anterior; o que o patchd pediu é dele, o resto veio por fora, e o que abriu uma porta vai ao
// SIEM. A página, a aba e a linha do tempo contam a mesma coisa.
func TestMudancasNaBIOS(t *testing.T) {
	ctx := context.Background()
	src := &complianceFalso{itens: map[string][]protocol.PendingItem{}}
	h, st, _ := ambientePaginas(t, api.WithCompliance(src), api.WithSettings(parametrosFixos{siem.AddrKey: "tls://siem.exemplo.local"}))
	n := navegador{t, h}
	m := n.registraComo(st, "a1b2c3d4-0000-4000-8000-000000000007", uuidA, "BRJ0007", "pc-bios")
	src.fleet.Machines = append(src.fleet.Machines, protocol.ComplianceStatus{MachineID: m.id, Hostname: "pc-bios", OS: "Windows 11 Pro", State: "em_dia", Reasons: []string{}, LastSeenAt: time.Now(), EvaluatedAt: time.Now()})
	lig := []string{"Disable", "Enable"}
	manda := func(senha bool, usb, rapido string) {
		t.Helper()
		rep := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, AgentVersion: "v1", CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Family: "windows", Hostname: "pc-bios"}, Hardware: &protocol.Hardware{Sources: []string{}, SerialNumber: "BRJ0007",
			Manufacturer: "HP", Model: "HP ProDesk 600 G5", Firmware: &protocol.Firmware{Interface: "hp", AdminPassword: &senha, Settings: []protocol.BIOSSetting{
				{Name: "USB Storage Boot", Value: usb, Kind: protocol.BIOSKindEnum, Possible: lig}, {Name: "Fast Boot", Value: rapido, Kind: protocol.BIOSKindEnum, Possible: lig}}}}}
		rep.Hash, _ = rep.ContentHash()
		b, _ := json.Marshal(rep)
		if r := envia(h, "POST", "/api/v1/agent/inventory", m.cred, b); r.Code != http.StatusCreated && r.Code != http.StatusOK {
			t.Fatalf("inventário: %d %s", r.Code, r.Body)
		}
	}
	manda(true, "Disable", "Enable")
	if l, _ := st.BIOSChanges(ctx, store.BIOSChangeFilter{}); len(l) != 0 {
		t.Fatalf("o primeiro inventário não muda nada: %+v", l)
	}
	// O patchd pede o Fast Boot desligado, e o agente recebe.
	params, _ := jobs.BIOSSettingsParamsJSON(jobs.BIOSSettingsParams{Vendor: "hp", BoxKey: "0123456789ab", Changes: []biosconfig.Change{{Name: "Fast Boot", Value: "Disable"}}})
	_, priv, _ := jobs.GenerateKey()
	job, err := jobs.Issue(ctx, st, priv, jobs.Request{MachineID: m.id, Type: jobs.TypeBIOSSettings, TTL: time.Hour, By: "ana", Params: params}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if l, err := st.DeliverJobs(ctx, m.id, time.Now()); err != nil || len(l) != 1 {
		t.Fatalf("entrega: %d %v", len(l), err)
	}
	manda(false, "Enable", "Disable")
	l, _ := st.BIOSChanges(ctx, store.BIOSChangeFilter{MachineID: m.id})
	por := map[string]store.BIOSChange{}
	for _, c := range l {
		por[c.Name] = c
	}
	if len(l) != 3 || por["Fast Boot"].Cause != bioschange.ByPatchd || por["Fast Boot"].Job != job.ID || por["USB Storage Boot"].Cause != bioschange.Outside || !por["USB Storage Boot"].Weaker || !por[bioschange.Password].Weaker {
		t.Fatalf("%+v", l)
	}
	ev, _ := st.SecurityEventsAfter(ctx, 0, 50)
	achou := false
	for _, e := range ev {
		achou = achou || e.Action == siem.BIOSOpened && e.MachineID == m.id && strings.Contains(e.Detail, "Senha de administrador: com senha → sem senha") && !strings.Contains(e.Detail, "Fast")
	}
	if !achou {
		t.Errorf("o SIEM não recebeu: %+v", ev)
	}

	const usb, fast = "Iniciar por pendrive ou HD externo: Desligado → Ligado", "tarefa "
	for url, quer := range map[string][2]bool{ // aparece o pen drive; aparece o que o patchd pediu
		"/painel/bios/mudancas": {true, false}, "/painel/bios/mudancas?ver=menos": {true, false}, "/painel/bios/mudancas?ver=todas": {true, true},
		"/painel/maquinas/" + m.id + "?aba=bios": {true, true},
	} {
		r := pagina(h, "GET", url, sessaoTeste, nil)
		pg := r.Body.String()
		if r.Code != http.StatusOK || strings.Contains(pg, usb) != quer[0] || strings.Contains(pg, fast) != quer[1] || !strings.Contains(pg, "por fora do patchd") {
			t.Errorf("%s: %d usb=%v tarefa=%v", url, r.Code, strings.Contains(pg, usb), strings.Contains(pg, fast))
		}
	}
	if pg := pagina(h, "GET", "/painel/maquinas/"+m.id+"?aba=tempo&tipo=bios", sessaoAdmin, nil).Body.String(); !strings.Contains(pg, "A BIOS mudou, por fora do patchd") || !strings.Contains(pg, "A BIOS mudou, pelo patchd") {
		t.Error("a linha do tempo não conta")
	}
	// O mesmo inventário de novo não repete.
	manda(false, "Enable", "Disable")
	if l, _ := st.BIOSChanges(ctx, store.BIOSChangeFilter{}); len(l) != 3 {
		t.Errorf("repetiu: %d", len(l))
	}
}
