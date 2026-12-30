package api_test

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func standardForm() url.Values {
	return url.Values{"id": {"0"}, "revisao": {"0"}, "nome": {"Financeiro"}, "ativo": {"1"}, "maquina": {"60ef97e4-0001"}, "grupos_ad": {`CORP\Financeiro`}, "atalho_nome": {"Portal"}, "atalho_tipo": {"site"}, "atalho_destino": {"https://financeiro.example"}, "atalho_icone": {"site"}, "atalho_os": {""}}
}

func TestStandardizationScriptScheduledOnCapableAgentCheckin(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	h, st, _ := ambientePaginas(t, api.WithJobKey(key), api.WithContent(t.TempDir(), nil))
	ctx := context.Background()
	uploaded := sobePacote(h, sessaoAdmin, "financeiro", "instalar.sh", []byte("#!/bin/sh\nexit 0\n"), url.Values{"entrada": {"instalar.sh"}})
	if uploaded.Code != 303 || strings.Contains(uploaded.Header().Get("Location"), "erro=") {
		t.Fatalf("upload: %d %s", uploaded.Code, uploaded.Header().Get("Location"))
	}
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, hash, "teste", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	m := registra(t, h, tok)
	if _, err := st.SaveInventory(ctx, m.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + strings.Repeat("a", 64), OS: protocol.OSInfo{Family: "linux", ID: "ubuntu", Arch: "amd64"}, Software: []protocol.Software{}}); err != nil {
		t.Fatal(err)
	}
	form := url.Values{"nome": {"Financeiro"}, "ativo": {"1"}, "todos": {"1"}, "instalador_pacote": {"1"}, "instalador_os": {"linux"}, "instalador_software": {"app-financeiro"}}
	if r := pagina(h, "POST", "/painel/padronizacao", sessaoAdmin, form); r.Code != 303 {
		t.Fatalf("salvar instalador: %d %s", r.Code, r.Body)
	}
	bundles, err := st.ScriptBundles(ctx)
	if err != nil || len(bundles) != 1 {
		t.Fatalf("pacote: %v %v", bundles, err)
	}
	// Mudar parâmetros no cadastro não altera a aprovação já fixada no grupo.
	if _, err := st.SetScriptExecution(ctx, bundles[0].ID, "instalar.sh", []string{"novo"}, 300); err != nil {
		t.Fatal(err)
	}
	check := protocol.CheckinRequest{AgentVersion: "teste", InventoryHash: "sha256:" + strings.Repeat("a", 64), SentAt: time.Now(), Capabilities: []string{protocol.CapabilityJobs}}
	raw, _ := json.Marshal(check)
	if r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, raw); r.Code != 200 {
		t.Fatal(r.Code)
	}
	list, _ := st.Jobs(ctx, m.MachineID, 10)
	if len(list) != 0 {
		t.Fatal("agente sem capacidade recebeu nova política")
	}
	check.Capabilities = append(check.Capabilities, protocol.CapabilityStandardization)
	raw, _ = json.Marshal(check)
	r := envia(h, "POST", "/api/v1/agent/checkin", m.Credential, raw)
	if r.Code != 200 {
		t.Fatalf("check-in: %d %s", r.Code, r.Body)
	}
	var response protocol.CheckinResponse
	if err := json.Unmarshal(r.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if len(response.Jobs) != 1 {
		t.Fatalf("jobs: %s", r.Body)
	}
	job, err := jobs.Verify(pub, response.Jobs[0], m.MachineID, time.Now(), 0)
	if err != nil || job.Type != jobs.TypeScript {
		t.Fatalf("assinatura: %+v %v", job, err)
	}
	params, err := jobs.ParseScriptParams(job.Params)
	if err != nil || len(params.Args) != 0 || params.SHA256 != bundles[0].SHA256 {
		t.Fatalf("aprovação mudou: %+v %v", params, err)
	}
}

func TestStandardizationPanelCRUDAndAuthorization(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	path := "/painel/padronizacao"
	if r := pagina(h, "GET", path, sessaoAdmin, nil); r.Code != 200 || !strings.Contains(r.Body.String(), "instalador_software") {
		t.Fatalf("página: %d %s", r.Code, r.Body)
	}
	if r := pagina(h, "GET", path, sessaoTeste, nil); r.Code != 403 {
		t.Fatal(r.Code)
	}
	form := standardForm()
	if r := pagina(h, "POST", path, sessaoAdmin, form, "Origin", "https://externo.example"); r.Code != 403 {
		t.Fatalf("origem externa: %d", r.Code)
	}
	if r := pagina(h, "POST", path, sessaoAdmin, form); r.Code != 303 {
		t.Fatalf("salvar: %d %s", r.Code, r.Body)
	}
	policies, err := st.StandardizationPolicies(context.Background())
	if err != nil || len(policies) != 1 || !policies[0].Enabled || len(policies[0].ADGroups) != 1 || len(policies[0].Machines) != 1 {
		t.Fatalf("destinos: %+v %v", policies, err)
	}
	form.Set("id", "1")
	form.Set("revisao", "1")
	form.Set("nome", "<script>alert(1)</script>")
	if r := pagina(h, "POST", path, sessaoAdmin, form); r.Code != 303 {
		t.Fatalf("editar: %d %s", r.Code, r.Body)
	}
	if r := pagina(h, "GET", path+"?grupo=1", sessaoAdmin, nil); r.Code != 200 || strings.Contains(r.Body.String(), "<script>alert(1)</script>") {
		t.Fatalf("escape: %d %s", r.Code, r.Body)
	}
	if r := pagina(h, "POST", path, sessaoAdmin, form); r.Code != 409 {
		t.Fatalf("edição obsoleta: %d", r.Code)
	}
	if r := pagina(h, "POST", path+"/1/excluir", sessaoAdmin, url.Values{"revisao": {"1"}}); r.Code != 409 {
		t.Fatalf("exclusão obsoleta: %d", r.Code)
	}
	if r := pagina(h, "POST", path+"/1/excluir", sessaoAdmin, url.Values{"revisao": {"2"}}); r.Code != 303 {
		t.Fatalf("excluir: %d %s", r.Code, r.Body)
	}
	policies, _ = st.StandardizationPolicies(context.Background())
	if len(policies) != 0 {
		t.Fatal("grupo não excluído")
	}
}

func TestStandardizationAgentPlanAndStaleReports(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	tok, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, hash, "padrão", time.Now().Add(time.Hour), 2); err != nil {
		t.Fatal(err)
	}
	m := registra(t, h, tok)
	if _, err := st.SaveInventory(ctx, m.MachineID, protocol.InventoryReport{SchemaVersion: 1, Hash: "standard", OS: protocol.OSInfo{Family: "linux", ID: "ubuntu"}, Software: []protocol.Software{}}); err != nil {
		t.Fatal(err)
	}
	p := store.StandardizationPolicy{Name: "RH", Enabled: true, ADGroups: []string{`CORP\RH`}, Shortcuts: []protocol.StandardShortcut{{Name: "Portal", Kind: "site", Target: "https://rh.example"}}}
	if _, err := st.SaveStandardizationPolicy(ctx, p); err != nil {
		t.Fatal(err)
	}
	user := protocol.SelfServiceUser{Account: `CORP\Ana`, Groups: []string{`CORP\RH`}}
	raw, _ := json.Marshal(user)
	r := envia(h, "POST", protocol.StandardizationPath, m.Credential, raw)
	if r.Code != 200 {
		t.Fatalf("plano: %d %s", r.Code, r.Body)
	}
	var plan protocol.StandardizationPlan
	if err := json.Unmarshal(r.Body.Bytes(), &plan); err != nil {
		t.Fatal(err)
	}
	if len(plan.Shortcuts) != 1 || len(plan.Policies) != 1 {
		t.Fatalf("grupo AD: %+v", plan)
	}
	report := protocol.StandardizationReport{SelfServiceUser: user, StandardizationResult: protocol.StandardizationResult{Revision: plan.Revision, Items: []protocol.StandardShortcutResult{{Name: "Portal", State: "aplicado"}}}}
	raw, _ = json.Marshal(report)
	if r := envia(h, "POST", protocol.StandardizationReportPath, m.Credential, raw); r.Code != 200 {
		t.Fatalf("relato: %d %s", r.Code, r.Body)
	}
	report.Revision = strings.Repeat("b", 64)
	raw, _ = json.Marshal(report)
	if r := envia(h, "POST", protocol.StandardizationReportPath, m.Credential, raw); r.Code != http.StatusConflict {
		t.Fatalf("revisão: %d %s", r.Code, r.Body)
	}
	if r := envia(h, "POST", protocol.StandardizationPath, "", raw); r.Code != 401 {
		t.Fatalf("sem credencial: %d", r.Code)
	}
}

// Os computadores do grupo são escritos ou colados, pelo nome, pelo patrimônio, pela série ou pelo ID. O que não se acha volta na tela com o texto, e nada é gravado.
func TestPadronizacaoComputadoresColados(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	if err := st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "41202", Building: "PREDIO A", Room: "SALA 1"}}, store.AssetImport{By: "ana.souza"}); err != nil {
		t.Fatal(err)
	}
	put := func(id, host, serial string) {
		t.Helper()
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "h" + id, OS: protocol.OSInfo{Family: "windows", ID: "windows", Hostname: host}, Hardware: &protocol.Hardware{SerialNumber: serial}}); err != nil {
			t.Fatal(err)
		}
	}
	_, tok := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, tok, "t", time.Now().Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	for i, x := range [][2]string{{"FIN-41200", "SERIE-A"}, {"FIN-41201", "SERIE-B"}, {"FIN-41202", "SERIE-C"}, {"GEMEO", "SERIE-D"}, {"gemeo", "SERIE-E"}} {
		id := fmt.Sprintf("maq-colada-%d", i)
		if _, err := st.Enroll(ctx, tok, identity.NewMachine{ID: id, CredentialHash: []byte(id), Evidence: protocol.IdentityEvidence{InstallID: id}}); err != nil {
			t.Fatal(err)
		}
		put(id, x[0], x[1])
	}
	form := func(list string) url.Values {
		return url.Values{"nome": {"Financeiro"}, "computadores": {list}, "atalho_nome": {"Portal"}, "atalho_tipo": {"site"}, "atalho_destino": {"https://financeiro.example"}, "atalho_icone": {"site"}, "atalho_os": {""}}
	}
	w := pagina(h, "POST", "/painel/padronizacao", sessaoAdmin, form("fin-41200\nNAO-EXISTE\ngemeo"))
	for _, want := range []string{"Não estão no parque: NAO-EXISTE.", "Há mais de um computador com: gemeo.", "fin-41200\nNAO-EXISTE\ngemeo</textarea>"} {
		if !strings.Contains(w.Body.String(), want) {
			t.Errorf("a recusa não traz %q", want)
		}
	}
	if l, _ := st.StandardizationPolicies(ctx); w.Code != 400 || len(l) != 0 {
		t.Fatalf("gravou com a lista errada: %d %v", w.Code, l)
	}
	w = pagina(h, "POST", "/painel/padronizacao", sessaoAdmin, form("fin-41200\r\n serie-b ;41202, maq-colada-4\r\n\r\nFIN-41200"))
	l, err := st.StandardizationPolicies(ctx)
	if err != nil || w.Code != 303 || len(l) != 1 || !slices.Equal(l[0].Machines, []string{"maq-colada-0", "maq-colada-1", "maq-colada-2", "maq-colada-4"}) {
		t.Fatalf("nome, série, patrimônio e ID: %d %+v %v", w.Code, l, err)
	}
	b := pagina(h, "GET", fmt.Sprintf("/painel/padronizacao?grupo=%d", l[0].ID), sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "Computadores do grupo (4)") || !strings.Contains(b, "FIN-41200\nFIN-41201\nFIN-41202\nmaq-colada-4</textarea>") {
		t.Error("o grupo não volta com os nomes, e com o ID no nome repetido")
	}
}

// O acompanhamento mostra quem tem grupo, com o que falta primeiro, em páginas.
func TestPadronizacaoAcompanhamentoEmPaginas(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	ctx := context.Background()
	now := time.Now().UTC()
	put := func(i int, state string, groups ...string) {
		t.Helper()
		id := fmt.Sprintf("std-%03d", i)
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "h" + id, OS: protocol.OSInfo{Family: "windows", ID: "windows", Hostname: "STD-" + id[4:]}}); err != nil {
			t.Fatal(err)
		}
		plan := protocol.StandardizationPlan{Revision: strings.Repeat("a", 64), Policies: groups}
		if state != "" {
			plan.Apps = []protocol.StandardAppState{{App: "editor", Name: "Editor", State: state}}
		}
		if err := st.SaveStandardizationState(ctx, store.StandardizationState{MachineID: id, Plan: plan, EvaluatedAt: now.Add(time.Duration(i) * time.Second)}); err != nil {
			t.Fatal(err)
		}
	}
	put(0, "falta", "Financeiro") // a mais antiga, e a única com algo faltando
	for i := 1; i < 60; i++ {
		put(i, "em_dia", "Financeiro")
	}
	put(60, "")
	first := pagina(h, "GET", "/painel/padronizacao", sessaoAdmin, nil).Body.String()
	rows := first[strings.Index(first, `id="acompanhamento"`):]
	if a, b := strings.Index(rows, "STD-000<"), strings.Index(rows, "STD-059<"); a < 0 || b < a {
		t.Errorf("o que falta não veio primeiro (%d, %d)", a, b)
	}
	if !strings.Contains(rows, "1 a 50 de 60") || strings.Contains(rows, "STD-060<") || strings.Contains(rows, "STD-001<") {
		t.Error("a primeira página não tem as 50 primeiras, ou mostra quem não tem grupo")
	}
	if second := pagina(h, "GET", "/painel/padronizacao?pagina=2", sessaoAdmin, nil).Body.String(); !strings.Contains(second, "51 a 60 de 60") || !strings.Contains(second, "STD-001<") {
		t.Error("a segunda página não tem o resto")
	}
}
