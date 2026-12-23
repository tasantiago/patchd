package api_test

import (
	"context"
	"encoding/json"
	"net/http"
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
)

const deHoje = `Suporte é "2026" 'x' <b>`

// senhasDeAntes: as que o último job da conta de suporte leva, já abertas pelo Mac.
func senhasDeAntes(t *testing.T, m *macDoFV, id string) (antes []string) {
	t.Helper()
	l, _ := m.st.Jobs(context.Background(), id, 50)
	i := slices.IndexFunc(l, func(j store.JobRow) bool { return j.Type == jobs.TypeLocalAdmin })
	if i < 0 {
		return nil
	}
	j, _, _ := m.st.JobForMachine(context.Background(), id, l[i].ID)
	var job jobs.Job
	_ = json.Unmarshal([]byte(j.Payload), &job)
	p, err := jobs.ParseLocalAdminParams(job.Params)
	if err != nil {
		t.Fatal(err)
	}
	env, _ := p.SealedOld()
	for _, e := range env {
		b, err := machinebox.Open(m.caixa, adminpw.PurposeMachine, e)
		if err != nil || strings.Contains(j.Payload, string(b)) {
			t.Fatalf("o Mac não abre, ou a senha está legível: %v", err)
		}
		antes = append(antes, string(b))
	}
	return append([]string{}, antes...)
}

// A senha de hoje, digitada para um Mac: vai fechada, na frente das outras, e só a quem sabe usá-la.
func TestAssumirAContaDeUmMac(t *testing.T) {
	m := novoMacDoFV(t)
	m.par[api.LocalAdminMacKey] = "suporte"
	trocar := func(senha string) string {
		r := pagina(m.h, "POST", "/painel/maquinas/"+maqWin+"/admin-local/trocar", sessaoAdmin, url.Values{"senha": {senha}})
		u, _ := url.Parse(local(r))
		return u.Query().Get("admin-local-erro")
	}
	quadro := func() string {
		_, b, _ := strings.Cut(pagina(m.h, "GET", "/painel/maquinas/"+maqWin+"?aba=seguranca", sessaoAdmin, nil).Body.String(), `id="admin-local"`)
		return b
	}
	m.contata(protocol.CapabilityLocalAdminMac)
	if strings.Contains(quadro(), `name="senha"`) {
		t.Error("o agente anterior não assume, e a tela pede a senha")
	}
	if e := trocar(deHoje); !strings.Contains(e, "atualize o agente") || senhasDeAntes(t, m, maqWin) != nil {
		t.Errorf("agente anterior: %q", e)
	}
	m.contata(protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver)
	if !strings.Contains(quadro(), `name="senha"`) {
		t.Error("falta o campo da senha de hoje")
	}
	if e := trocar("a\nb"); !strings.Contains(e, "sem quebra de linha") || senhasDeAntes(t, m, maqWin) != nil {
		t.Errorf("com quebra de linha: %q", e)
	}
	if e := trocar(deHoje); e != "" {
		t.Fatal(e)
	}
	if antes := senhasDeAntes(t, m, maqWin); !slices.Equal(antes, []string{deHoje}) {
		t.Errorf("foram %q", antes)
	}
	l, _ := m.st.LocalAdminPasswords(context.Background(), maqWin)
	mandaResultado(t, m.h, m.cred, l[0].JobID, protocol.JobResult{Status: protocol.JobResultOK, Detail: "senha de suporte trocada", FinishedAt: time.Now()})
	if strings.Contains(quadro(), `name="senha"`) {
		t.Error("a conta já é do patchd, e a tela ainda pede a senha de hoje")
	}
	ev, _ := m.st.AuditEvents(context.Background(), store.AuditFilter{Action: "admin_local.trocar"})
	if len(ev) != 1 || !strings.Contains(ev[0].Detail, "com a senha de hoje digitada") || strings.Contains(ev[0].Detail, deHoje) || strings.Contains(m.log.String(), deHoje) {
		t.Errorf("trilha: %+v", ev)
	}
}

// A senha de hoje, guardada uma vez, serve para assumir a conta em todos os Macs; e cada um passa a ter a própria.
func TestAssumirTodosOsMacs(t *testing.T) {
	ctx := context.Background()
	m := novoMacDoFV(t)
	page := func(sessao string) string {
		_, b, _ := strings.Cut(pagina(m.h, "GET", "/painel/macs", sessao, nil).Body.String(), `id="conta-de-suporte"`)
		b, _, _ = strings.Cut(b, `<h2>Versões do macOS</h2>`)
		return b
	}
	acao := func(onde string, f url.Values) url.Values {
		t.Helper()
		r := pagina(m.h, "POST", "/painel/macs/conta-de-suporte/"+onde, sessaoAdmin, f)
		u, _ := url.Parse(local(r))
		if r.Code != http.StatusSeeOther || u.Fragment != "conta-de-suporte" {
			t.Fatalf("%s: %d %s", onde, r.Code, local(r))
		}
		return u.Query()
	}
	const outro, antigo, pronto = "7aa604f7-0002", "60ef97e4-0001", "aaaa0000-0004"
	guardaDeAntes := adminpw.Generate()
	for id, caps := range map[string][]string{maqWin: {protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver}, outro: {protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver},
		pronto: {protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver}, antigo: {protocol.CapabilityLocalAdminMac}} {
		_, _ = m.st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: "26.7.5", Hostname: id}})
		if _, err := m.st.CheckInAll(ctx, id, store.Checkin{Capabilities: caps, At: time.Now(), State: &protocol.MachineState{CollectedAt: time.Now(), BoxKey: machinebox.EncodePublic(m.caixaPub), Mac: &protocol.MacState{}}}); err != nil {
			t.Fatal(err)
		}
	}
	if b := page(sessaoAdmin); !strings.Contains(b, "Escolha a conta em") {
		t.Errorf("sem a conta escolhida: %s", b)
	}
	if e := acao("assumir", nil).Get("suporte-erro"); !strings.Contains(e, "escolha antes a conta") {
		t.Errorf("sem a conta escolhida: %q", e)
	}
	m.par[api.LocalAdminMacKey] = "suporte"
	env, _ := adminpw.Seal(m.guardaPub, pronto, guardaDeAntes)
	n, _, _ := m.st.CreateLocalAdmin(ctx, store.LocalAdminPassword{MachineID: pronto, Account: "suporte", Escrow: env, EscrowKeyID: machinebox.KeyID(m.guardaPub), CreatedAt: time.Now(), CreatedBy: "x"})
	_, _ = m.st.SettleLocalAdmin(ctx, n, 0, store.BIOSActive, "", time.Now())
	if b := page(sessaoAdmin); !strings.Contains(b, "com a senha na guarda: 1 · sem ela: 2 · com o agente anterior: 1") || !strings.Contains(b, "Assumir a conta nos 2 que faltam") || !strings.Contains(b, "/conta-de-suporte/guardar") {
		t.Errorf("o quadro: %s", b)
	}
	if b := page(sessaoTeste); b != "" {
		t.Errorf("a leitura vê o quadro: %s", b)
	}

	motivo := "todos os Macs têm a mesma"
	for diz, f := range map[string]url.Values{
		"informe o motivo":    {"senha": {deHoje}, "confirmacao": {deHoje}, "motivo": {"x"}},
		"são diferentes":      {"senha": {deHoje}, "confirmacao": {"outra"}, "motivo": {motivo}},
		"sem quebra de linha": {"senha": {""}, "motivo": {motivo}},
	} {
		if e := acao("guardar", f).Get("suporte-erro"); !strings.Contains(e, diz) {
			t.Errorf("%s: %q", diz, e)
		}
	}
	if _, ok, _ := m.st.MacSupportPassword(ctx, "suporte"); ok {
		t.Fatal("guardou o que recusou")
	}
	if v := acao("guardar", url.Values{"senha": {deHoje}, "confirmacao": {deHoje}, "motivo": {motivo}}); v.Get("senha-de-hoje") != "guardada" {
		t.Fatal(v)
	}
	if b := page(sessaoAdmin); !strings.Contains(b, "Senha de hoje guardada em") || strings.Contains(b, deHoje) || strings.Contains(b, "/conta-de-suporte/guardar") || !strings.Contains(b, "/conta-de-suporte/apagar") {
		t.Errorf("guardada: %s", b)
	}
	if v := acao("assumir", nil); v.Get("assumidos") != "2" || v.Get("recusados") != "0" {
		t.Errorf("assumir: %v", v)
	}
	for id, quer := range map[string][]string{maqWin: {deHoje}, outro: {deHoje}, pronto: nil, antigo: nil} {
		if antes := senhasDeAntes(t, m, id); !slices.Equal(antes, quer) {
			t.Errorf("%s: %q", id, antes)
		}
	}
	if v := acao("assumir", nil); v.Get("assumidos") != "0" { // os dois já têm a troca a caminho
		t.Errorf("de novo: %v", v)
	}
	if b := page(sessaoAdmin); !strings.Contains(b, "Apague-a") {
		t.Errorf("a senha de hoje não serve para mais nada, e a tela não diz: %s", b)
	}
	// O que já tem a senha na guarda a usa primeiro; a de hoje vai junto, porque alguém pode ter voltado a ela.
	if r := pagina(m.h, "POST", "/painel/maquinas/"+pronto+"/admin-local/trocar", sessaoAdmin, nil); strings.Contains(local(r), "erro") {
		t.Fatal(local(r))
	}
	if antes := senhasDeAntes(t, m, pronto); !slices.Equal(antes, []string{guardaDeAntes, deHoje}) {
		t.Errorf("com a da guarda: %q", antes)
	}
	if v := acao("apagar", url.Values{"motivo": {motivo}}); v.Get("senha-de-hoje") != "apagada" {
		t.Error(v)
	}
	if _, ok, _ := m.st.MacSupportPassword(ctx, "suporte"); ok {
		t.Error("não apagou")
	}
	for _, a := range []string{"admin_local.senha_de_hoje", "admin_local.senha_de_hoje.apagar", "admin_local.assumir_lote"} {
		if ev, _ := m.st.AuditEvents(ctx, store.AuditFilter{Action: a}); len(ev) != 1 || strings.Contains(ev[0].Detail, deHoje) {
			t.Errorf("%s na trilha: %+v", a, ev)
		}
	}
	if strings.Contains(m.log.String(), deHoje) {
		t.Error("a senha foi para o log")
	}
	if r := pagina(m.h, "POST", "/painel/macs/conta-de-suporte/outra", sessaoAdmin, nil); r.Code != http.StatusNotFound {
		t.Errorf("ação desconhecida: %d", r.Code)
	}
}

// Trocada a chave de guarda, a senha de hoje guardada com a anterior não abre: a tela diz, e ela não vai a ninguém.
func TestSenhaDeHojeDeOutraGuarda(t *testing.T) {
	ctx := context.Background()
	m := novoMacDoFV(t)
	m.par[api.LocalAdminMacKey] = "suporte"
	_, _ = m.st.SaveInventory(ctx, maqWin, protocol.InventoryReport{SchemaVersion: 1, Hash: "x", OS: protocol.OSInfo{ID: "macos", Name: "macOS", Version: "26.7.5"}})
	m.contata(protocol.CapabilityLocalAdminMac, protocol.CapabilityMacTakeOver)
	outra, _ := machinebox.Generate()
	pub, _ := machinebox.Public(outra)
	env, _ := adminpw.SealShared(pub, "suporte", deHoje)
	if err := m.st.SetMacSupportPassword(ctx, store.MacSupportPassword{Account: "suporte", Escrow: env, EscrowKeyID: machinebox.KeyID(pub), SetAt: time.Now(), SetBy: "ana"}); err != nil {
		t.Fatal(err)
	}
	if b := pagina(m.h, "GET", "/painel/macs", sessaoAdmin, nil).Body.String(); !strings.Contains(b, "guarde de novo") || !strings.Contains(b, "/conta-de-suporte/guardar") {
		t.Error("a tela não diz que a senha guardada não abre")
	}
	r := pagina(m.h, "POST", "/painel/macs/conta-de-suporte/assumir", sessaoAdmin, nil)
	if !strings.Contains(local(r), "assumidos=1") || len(senhasDeAntes(t, m, maqWin)) != 0 {
		t.Errorf("%s: %q", local(r), senhasDeAntes(t, m, maqWin))
	}
}
