package api_test

import (
	"encoding/json"
	"html"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

const maqOutra = "92fc3b93-0009"

// parqueDeGente: ana está na SALA-1 agora e já usou a SALA-2; joão usou só a SALA-2, há tempos.
func parqueDeGente(t *testing.T, st *store.Memory) {
	t.Helper()
	ctx := t.Context()
	for id, nome := range map[string]string{maqWin: "SALA-900001", maqOutra: "SALA-900002"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows", Name: "Windows 11 Pro", Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
	}
	_ = st.SaveHostState(ctx, maqWin, &protocol.MachineState{Users: []protocol.LoggedUser{
		{Account: contaAna, DisplayName: "Ana Conceição <Souza>", Session: protocol.SessionConsole, Active: true}, {Account: "local", Session: protocol.SessionTerminal, Active: true}}}, "192.0.2.7")
	_ = st.ReplaceAssetLocations(ctx, []store.AssetLocation{{Tombo: "900001", Building: "ANEXO", Room: "SALA 1"}}, store.AssetImport{By: "t", File: "p.csv"})
	hoje := time.Now().UTC()
	nota := func(id, conta, nome string, dias int) {
		if err := st.NoteMachinePeople(ctx, id, []store.PersonSeen{{Account: strings.ToLower(conta), Name: nome}}, hoje.AddDate(0, 0, -dias)); err != nil {
			t.Fatal(err)
		}
	}
	nota(maqWin, contaAna, "Ana Conceição <Souza>", 0)
	nota(maqOutra, contaAna, "", 40)
	nota(maqOutra, `EXEMPLO\joao.lima`, "João Lima", 60)
}

// A pessoa é achada pelo pedaço do nome, sem acento, esteja ou não na frente de um computador; e a página
// junta onde ela está, a conta, o que pediu e o resumo.
func TestQuemEstaLigando(t *testing.T) {
	ctx := t.Context()
	par := &parametrosVivos{parametrosFixos: parametrosFixos{api.ITSMNameKey: "Portal", api.ITSMURLKey: "https://chamados.exemplo.local/novo?eq={computador}&u={usuario}&d={resumo}"}}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	parqueDeGente(t, st)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	busca := func(q string) (string, string) {
		t.Helper()
		r := pagina(h, "GET", "/painel/pessoas?q="+url.QueryEscape(q), sessaoN1, nil)
		return r.Header().Get("Location"), html.UnescapeString(r.Body.String())
	}
	ana := "/painel/pessoas/ver?conta=EXEMPLO%5Cana.souza"
	if l, _ := busca("conceicao ana"); !strings.EqualFold(l, ana) {
		t.Fatalf("uma só, direto: %q", l)
	}
	if l, _ := busca("JOAO"); !strings.EqualFold(l, "/painel/pessoas/ver?conta=exemplo%5Cjoao.lima") {
		t.Errorf("quem está com o computador desligado: %q", l)
	}
	if _, b := busca("a"); !strings.Contains(b, "SALA-900001 (Anexo · Sala 1), ") || !strings.Contains(b, "em nenhum agora; usou um em ") || strings.Index(b, "Ana Conceição") > strings.Index(b, "João Lima") || strings.Contains(b, ">local<") {
		t.Errorf("a lista, com quem está conectado na frente:\n%s", b)
	}
	if l, b := busca("<zé>"); l != "" || !strings.Contains(b, "Ninguém com “<zé>”") {
		t.Error("ninguém")
	}
	ver := func(conta string) string {
		t.Helper()
		r := pagina(h, "GET", "/painel/pessoas/ver?"+url.Values{"conta": {conta}}.Encode(), sessaoN1, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", conta, r.Code)
		}
		return html.UnescapeString(r.Body.String())
	}
	tem := func(b string, quer ...string) {
		t.Helper()
		for _, s := range quer {
			if !strings.Contains(b, s) {
				t.Errorf("falta %q em\n%s", s, b[max(0, strings.Index(b, "<h1>")):])
			}
		}
	}
	b := ver(contaAna)
	tem(b, "<h1>Ana Conceição <Souza></h1>", `<b>SALA-900001</b></a> · Anexo · Sala 1`, "na frente dele", "192.0.2.7", "Outros computadores que ela usou", "SALA-900002", "em 1 dia(s), desde ",
		"Pessoa: Ana Conceição <Souza> (EXEMPLO\\ana.souza)\nComputador: SALA-900001\n", "Conta bloqueada ou senha vencida?", "eq=SALA-900001&u=ana.souza&d=Pessoa%3A%20Ana")
	if strings.Contains(b, "<Souza>") && !strings.Contains(pagina(h, "GET", "/painel/pessoas/ver?conta="+url.QueryEscape(contaAna), sessaoN1, nil).Body.String(), "&lt;Souza&gt;") {
		t.Error("o nome sai escapado")
	}
	// A conta: só o que é dela, do diagnóstico mais novo que a encontrou.
	venceu := time.Now().Add(-time.Hour)
	d := protocol.Diagnosis{CollectedAt: time.Now().UTC(), Accounts: []protocol.DiagAccount{{Account: strings.ToUpper(contaAna), Locked: true}, {Account: `EXEMPLO\bia`, PasswordExpired: true}},
		Certs:  []protocol.DiagCert{{Person: contaAna, Name: "ANA", ICP: true, Until: venceu}, {Person: `EXEMPLO\bia`, Name: "BIA CERT", ICP: true, Until: venceu}},
		Shares: []protocol.DiagShare{{Person: `EXEMPLO\bia`, Path: `\\arq01\da-bia`, Problem: protocol.ShareDenied}}}
	if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{MachineID: maqWin, ReceivedAt: time.Now().UTC(), Data: d}); err != nil {
		t.Fatal(err)
	}
	b = ver(contaAna)
	tem(b, "A conta dela", "está bloqueada", "no diagnóstico de ", ", em SALA-900001")
	if strings.Contains(b, `EXEMPLO\bia`) || strings.Contains(b, "da-bia") || strings.Contains(b, "BIA CERT") {
		t.Error("a conta de outra pessoa apareceu")
	}
	// João não está em lugar nenhum: o último computador é o principal.
	tem(ver(`exemplo\JOAO.lima`), "<h1>João Lima</h1>", "Em nenhum computador com o agente.", "O último foi o <a", "SALA-900002", "Computadores que ela usou", "Resumo para o chamado")
	if r := pagina(h, "GET", "/painel/pessoas/ver?conta=ninguem", sessaoN1, nil); r.Code != http.StatusNotFound || !strings.Contains(r.Body.String(), "Ninguém com “ninguem”") {
		t.Errorf("conta desconhecida: %d", r.Code)
	}
	for _, u := range []string{"/painel/pessoas", "/painel/pessoas?q=ana", ana} {
		if r := pagina(h, "GET", u, sessaoTeste, nil); r.Code != http.StatusForbidden {
			t.Errorf("%s com o perfil leitura: %d", u, r.Code)
		}
	}
	// Do computador à pessoa, só para quem atende.
	if b := pagina(h, "GET", "/painel/maquinas/"+maqWin, sessaoN1, nil).Body.String(); strings.Count(b, `href="/painel/pessoas/ver?conta=EXEMPLO%5Cana.souza"`) != 2 || !strings.Contains(b, `href="/painel/pessoas"`) {
		t.Error("a página do computador não leva à pessoa")
	}
	if b := pagina(h, "GET", "/painel/maquinas/"+maqWin, sessaoTeste, nil).Body.String(); strings.Contains(b, "/painel/pessoas") || !strings.Contains(b, "Ana Concei") {
		t.Error("na leitura, o nome sem o link")
	}
}

// O que a pessoa pediu sozinha: explica muita ligação.
func TestOQueAPessoaPediu(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	par := parametrosFixos{api.HelpFixesKey: "dns"}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithJobKey(priv), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	parqueDeGente(t, st)
	ehWindows(t, st, maqWin)
	_ = st.SetMachineCapabilities(t.Context(), maqWin, []string{protocol.CapabilityQuickFix, protocol.CapabilitySecurityFix})
	r := tentaResolver(t, h, cred, contaAna, jobs.QuickFixDNS)
	mandaResultado(t, h, cred, r.JobID, protocol.JobResult{Status: protocol.JobResultFailed, Detail: "ipconfig: código 1", FinishedAt: time.Now()})
	b := pagina(h, "GET", "/painel/pessoas/ver?conta="+url.QueryEscape(contaAna), sessaoAdmin, nil).Body.String()
	if !strings.Contains(b, "O que ela pediu pela Central") || !strings.Contains(b, "Limpar o cache de DNS") || !strings.Contains(b, "ipconfig: código 1") {
		t.Errorf("o pedido dela:\n%s", b[max(0, strings.Index(b, "<h1>")):])
	}
	if b := pagina(h, "GET", "/painel/pessoas/ver?conta="+url.QueryEscape(`exemplo\joao.lima`), sessaoAdmin, nil).Body.String(); strings.Contains(b, "pediu pela Central") {
		t.Error("o pedido de outra pessoa")
	}
}

// A busca do topo: o computador continua direto; só o que casa apenas com gente leva a "Quem está ligando?".
func TestBuscaDoTopoAchaAPessoa(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	parqueDeGente(t, st)
	abreSessaoDe(t, st, sessaoN1, "bia.lima", panel.RoleSupport)
	vai := func(q, sessao string) string {
		return strings.ToLower(pagina(h, "GET", "/painel/buscar?q="+url.QueryEscape(q), sessao, nil).Header().Get("Location"))
	}
	for q, quer := range map[string]string{"SALA-900001": "/painel/maquinas/" + maqWin, "192.0.2.7": "/painel/maquinas/" + maqWin, "ana.souza": "/painel/maquinas/" + maqWin,
		"joao": "/painel/pessoas/ver?conta=exemplo%5cjoao.lima", "sala": "/painel/inventario?q=sala", "zzz": "/painel/inventario?q=zzz"} {
		if l := vai(q, sessaoN1); l != strings.ToLower(quer) {
			t.Errorf("%s: %s, quero %s", q, l, quer)
		}
	}
	if l := vai("joao", sessaoTeste); l != "/painel/inventario?q=joao" {
		t.Errorf("perfil leitura: %s", l)
	}
}

func TestPessoaNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	r := novoRobo(t)
	parqueDeGente(t, r.st)
	if s := tgTexto(r.diz(t, "/pessoa")); !strings.Contains(s, "/pessoa maria conc") {
		t.Errorf("sem nome:\n%s", s)
	}
	if s := tgTexto(r.diz(t, "/pessoa zzz")); !strings.Contains(s, "Ninguém com “zzz”") {
		t.Errorf("ninguém:\n%s", s)
	}
	lista := r.diz(t, "/pessoa a")
	if s := tgTexto(r.toca(t, tgBotao(lista, "João Lima"))); !strings.Contains(s, "👤 João Lima") || !strings.Contains(s, "Em nenhum computador agora; o último foi o SALA-900002") {
		t.Errorf("da lista:\n%s", s)
	}
	cs := r.diz(t, "/pessoa conceicao")
	if s := tgTexto(cs); !strings.Contains(s, "👤 Ana Conceição <Souza>") || !strings.Contains(s, "SALA-900001 · Anexo · Sala 1 · ") || !strings.Contains(s, "na frente dele") {
		t.Errorf("a pessoa:\n%s", s)
	}
	if s := tgTexto(r.toca(t, tgBotao(cs, "Resumo para o chamado"))); !strings.Contains(s, "Computador: SALA-900001") {
		t.Errorf("o resumo:\n%s", s)
	}
	if s := tgTexto(r.toca(t, tgBotao(cs, "Abrir o SALA-900001"))); !strings.Contains(s, "🖥 SALA-900001") {
		t.Errorf("o computador:\n%s", s)
	}
	if _, err := json.Marshal(cs); err != nil {
		t.Fatal(err)
	}
}
