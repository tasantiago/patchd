package api_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/window"
)

// encomendada: a última encomenda do Mac, e a senha da conta que autoriza, aberta por ele. Fecha o job, para caber outro.
func (m *macDoFV) encomendada() (p jobs.MacUpdateParams, senha string) {
	m.t.Helper()
	ctx := context.Background()
	l, _ := m.st.Jobs(ctx, maqWin, 50)
	i := slices.IndexFunc(l, func(j store.JobRow) bool { return j.Type == jobs.TypeMacUpdate && !jobs.Final(j.State) })
	if i < 0 {
		m.t.Fatal("nenhuma encomenda")
	}
	j, _, _ := m.st.JobForMachine(ctx, maqWin, l[i].ID)
	var job jobs.Job
	_ = json.Unmarshal([]byte(j.Payload), &job)
	p, err := jobs.ParseMacUpdateParams(job.Params)
	if err != nil {
		m.t.Fatal(err)
	}
	if p.Account != "" {
		env, _ := base64.StdEncoding.DecodeString(p.Password)
		b, err := machinebox.Open(m.caixa, adminpw.PurposeMachine, env)
		if err != nil || p.BoxKey != machinebox.KeyID(m.caixaPub) || strings.Contains(j.Payload, string(b)) || strings.Contains(m.log.String(), string(b)) {
			m.t.Errorf("o Mac não abre, ou a senha está legível: %v", err)
		}
		senha = string(b)
	}
	if _, err := m.st.CancelJob(ctx, j.ID, "teste"); err != nil {
		m.t.Fatal(err)
	}
	return p, senha
}

// docs/macos.md: no Apple Silicon em que a conta de suporte abre o disco, quem pede pode deixar o Mac instalar e reiniciar sozinho.
// A senha vai fechada para aquele Mac; sem a conta, nada muda: é a vez da pessoa.
func TestAppleSiliconSozinho(t *testing.T) {
	const tahoe = "macOS Tahoe 26.7.5-25G450"
	ctx, agora, sim, nao := context.Background(), time.Now().UTC(), true, false
	src := &complianceFalso{
		fleet: protocol.ComplianceFleet{EvaluatedAt: agora, Machines: []protocol.ComplianceStatus{
			{MachineID: maqWin, Hostname: "mac-ana", OS: "macOS 26.7.3", State: "faltando", Pending: 1, PendingUnit: "CVEs", LastSeenAt: agora, EvaluatedAt: agora}}},
		itens: map[string][]protocol.PendingItem{maqWin: {{ID: "CVE-2026-2001", FixedIn: "26.7.5"}}}}
	novo := func(t *testing.T) (*macDoFV, string) {
		m := macDoFVCom(t, true, api.WithCompliance(src))
		m.par[api.LocalAdminMacKey] = "suporte"
		predioComJanela(t, m.st, window.Window{Days: window.AllDays, Start: 2 * time.Hour, Duration: 3 * time.Hour, Location: time.UTC})
		m.estado = protocol.MacState{AppleSilicon: &sim, Owners: []string{"ana.souza", "suporte"}}
		_, _ = m.st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: "26.7.3", Hostname: "mac-ana"}})
		_ = m.st.SaveScan(ctx, maqWin, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: agora, Scans: []protocol.ScanResult{{Source: "softwareupdate", Missing: []protocol.MissingUpdate{
			{ID: tahoe, Title: "macOS Tahoe 26.7.5", Package: "macOS", FixedVersion: "26.7.5", Classification: "update", RestartRequired: true, SizeBytes: 2940709 << 10}}}}})
		_, _ = m.st.ApprovePatch(ctx, store.PatchApproval{Item: "CVE-2026-2001", FixedIn: "26.7.5", ApprovedBy: "thyago", ApprovedAt: agora})
		return m, adminpw.Generate()
	}
	caps := []string{protocol.CapabilityMacUpdate, protocol.CapabilityMacAlone}
	cartao := func(m *macDoFV) string {
		_, b, _ := strings.Cut(pagina(m.h, "GET", "/painel/maquinas/"+maqWin+"?aba=pendencias", sessaoAdmin, nil).Body.String(), `id="macos"`)
		return b
	}
	pede := func(m *macDoFV, onde string, mais url.Values) (jobs.MacUpdateParams, string) {
		m.t.Helper()
		f := url.Values{"quando": {"agora"}, "prazo": {"7"}, "item": {tahoe}, "mac": {maqWin}}
		for k, v := range mais {
			f[k] = v
		}
		if loc := local(pagina(m.h, "POST", onde, sessaoAdmin, f)); !strings.Contains(loc, "criado=1") && !strings.Contains(loc, "pedidos=1") {
			m.t.Fatalf("%s: %s", onde, loc)
		}
		return m.encomendada()
	}
	umMac, sozinho := "/painel/maquinas/"+maqWin+"/macos/atualizar", url.Values{"sozinho": {"1"}}

	m, senha := novo(t)
	m.guardaSenha("suporte", senha, store.BIOSActive, m.guardaPub)
	m.contata(caps...)
	if b := cartao(m); !strings.Contains(b, "o patchd autoriza com a conta suporte.") || !strings.Contains(b, "Também pode autorizar, na janela do próprio macOS: ana.souza.") || !strings.Contains(b, `name="sozinho"`) {
		t.Errorf("o cartão: %s", b[:min(len(b), 900)])
	}
	if p, pw := pede(m, umMac, nil); p.Account != "" || pw != "" || p.AloneUntil != nil {
		t.Errorf("sem deixar, a senha foi: %+v", p)
	}
	for _, onde := range []string{umMac, "/painel/macs/atualizar"} {
		if p, pw := pede(m, onde, sozinho); p.Account != "suporte" || pw != senha || p.AloneUntil == nil || p.AloneUntil.Sub(agora) > 7*time.Hour {
			t.Errorf("%s: %+v, a senha certa: %t", onde, p, pw == senha)
		}
	}
	// Quem usa o Mac não autoriza: a permissão vale até o prazo, porque a vez da pessoa não resolveria nada.
	m.estado.Owners = []string{"rui.lima", "suporte"}
	m.contata(caps...)
	if p, pw := pede(m, umMac, sozinho); pw != senha || p.AloneUntil == nil || !p.AloneUntil.Equal(*p.Deadline) {
		t.Errorf("quem usa não autoriza: %+v", p)
	}
	// Na janela do prédio, vale a janela, e não o prazo.
	paraOPredio(t, m.st, maqWin)
	if p, pw := pede(m, umMac, url.Values{"quando": {"janela"}}); pw != senha || p.Start == nil || p.AloneUntil == nil || !p.AloneUntil.After(*p.Start) || p.AloneUntil.Sub(*p.Start) > 24*time.Hour {
		t.Errorf("na janela: %+v", p)
	}
	// Só a conta de suporte abre o disco: a frase não sobra.
	m.estado.Owners = []string{"suporte"}
	m.contata(caps...)
	if b := cartao(m); !strings.Contains(b, "o patchd autoriza com a conta suporte.") || strings.Contains(b, "Também") {
		t.Errorf("só o suporte: %s", b[:min(len(b), 900)])
	}

	outra, _ := machinebox.Generate()
	outraPub, _ := machinebox.Public(outra)
	for nome, muda := range map[string]func(m *macDoFV, senha string) []string{
		"o agente anterior": func(m *macDoFV, senha string) []string {
			m.guardaSenha("suporte", senha, store.BIOSActive, m.guardaPub)
			return caps[:1]
		},
		"a conta não abre o disco": func(m *macDoFV, senha string) []string {
			m.guardaSenha("suporte", senha, store.BIOSActive, m.guardaPub)
			m.estado.Owners = []string{"ana.souza"}
			return caps
		},
		"a senha não está na guarda": func(*macDoFV, string) []string { return caps },
		"a senha é de outra chave de guarda": func(m *macDoFV, senha string) []string {
			m.guardaSenha("suporte", senha, store.BIOSActive, outraPub)
			return caps
		},
		"a senha é de outra conta": func(m *macDoFV, senha string) []string {
			m.guardaSenha("ti", senha, store.BIOSActive, m.guardaPub)
			return caps
		},
		"nenhuma conta escolhida": func(m *macDoFV, senha string) []string {
			m.guardaSenha("suporte", senha, store.BIOSActive, m.guardaPub)
			m.par[api.LocalAdminMacKey] = ""
			return caps
		},
		"é um Intel": func(m *macDoFV, senha string) []string {
			m.guardaSenha("suporte", senha, store.BIOSActive, m.guardaPub)
			m.estado.AppleSilicon, m.estado.Owners = &nao, []string{"rui.lima", "suporte"}
			return caps
		},
	} {
		m, senha := novo(t)
		m.contata(muda(m, senha)...)
		if b := cartao(m); strings.Contains(b, "o patchd autoriza") || strings.Contains(b, `name="sozinho"`) != (nome == "é um Intel") {
			t.Errorf("%s: a tela oferece o que não dá: %s", nome, b[:min(len(b), 900)])
		}
		if p, pw := pede(m, umMac, sozinho); p.Account != "" || pw != "" {
			t.Errorf("%s: mandou a senha: %+v", nome, p)
		} else if nome == "é um Intel" && (p.AloneUntil == nil || p.AloneUntil.Sub(agora) > 7*time.Hour) { // sem precisar de quem autorize, a vez da pessoa chega
			t.Errorf("%s: sozinho até %v", nome, p.AloneUntil)
		}
	}
}
