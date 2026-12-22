package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// noPredio põe a máquina num prédio, pelo tombo do inventário.
func noPredio(t *testing.T, st *store.Memory, ids map[string]string) {
	t.Helper()
	ctx := context.Background()
	var bens []store.AssetLocation
	n := 9000
	for id, predio := range ids {
		n++
		tombo := fmt.Sprint(n)
		bens = append(bens, store.AssetLocation{Tombo: tombo, Building: predio})
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id + tombo, OS: protocol.OSInfo{Family: "windows", Hostname: "PC-" + tombo}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := st.ReplaceAssetLocations(ctx, bens, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
}

func avisosDaMaquina(t *testing.T, h http.Handler, cred string) string {
	t.Helper()
	b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
	r := envia(h, "POST", protocol.SelfServiceNoticesPath, cred, b)
	var l protocol.SelfServiceNotices
	if err := json.Unmarshal(r.Body.Bytes(), &l); err != nil || r.Code != http.StatusOK {
		t.Fatalf("avisos: %d %s", r.Code, r.Body)
	}
	var s []string
	for _, n := range l.Notices {
		s = append(s, n.Text)
	}
	return strings.Join(s, "|")
}

// Publicar é do admin; o aviso de um prédio só chega lá; o de problema vem antes; repetido,
// curto, sem prazo ou para um prédio sem ninguém, não sai; encerrado, some.
func TestAvisosDaTI(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(parametrosFixos{}))...)
	a, b := credencialDe(t, st, maqWin), credencialDe(t, st, "outra-0001")
	noPredio(t, st, map[string]string{maqWin: "ANEXO EXEMPLO", "outra-0001": "SEDE EXEMPLO"})
	publica := func(sessao, texto, predio, nivel, horas string) (int, string) {
		r := pagina(h, "POST", "/painel/avisos/publicar", sessao, url.Values{"texto": {texto}, "predio": {predio}, "nivel": {nivel}, "horas": {horas}})
		loc, _ := url.QueryUnescape(r.Header().Get("Location"))
		return r.Code, loc
	}
	ver := func(sessao, q string) string { return pagina(h, "GET", "/painel/avisos"+q, sessao, nil).Body.String() }
	if !strings.Contains(ver(sessaoTeste, ""), "Nenhum aviso ainda") || strings.Contains(ver(sessaoTeste, ""), "/publicar") {
		t.Error("a leitura vê a lista, sem o formulário")
	}
	if c, _ := publica(sessaoTeste, "a internet caiu", "", "atencao", "4"); c != http.StatusForbidden {
		t.Errorf("leitura: %d", c)
	}
	for quer, x := range map[string][4]string{"o texto": {"oi", "", "atencao", "4"}, "tipo do aviso": {"a internet caiu", "", "urgente", "4"}, "até quando": {"a internet caiu", "", "atencao", "999"},
		"nenhum computador está nesse prédio": {"a internet caiu", "LUA", "atencao", "4"}} {
		if _, loc := publica(sessaoAdmin, x[0], x[1], x[2], x[3]); !strings.Contains(loc, quer) {
			t.Errorf("%s: %s", quer, loc)
		}
	}
	if s := avisosDaMaquina(t, h, a); s != "" {
		t.Errorf("nada publicado: %s", s)
	}
	for _, x := range [][4]string{{"Manutenção no sábado", "", "info", "72"}, {"A internet do anexo <caiu>", "ANEXO EXEMPLO", "atencao", "4"}} {
		if _, loc := publica(sessaoAdmin, x[0], x[1], x[2], x[3]); !strings.Contains(loc, "feito=publicado") {
			t.Fatalf("%s: %s", x[0], loc)
		}
	}
	if _, loc := publica(sessaoAdmin, " Manutenção no sábado\r\n", "", "info", "4"); !strings.Contains(loc, "já está valendo") {
		t.Error(loc)
	}
	if s := avisosDaMaquina(t, h, a); s != "A internet do anexo <caiu>|Manutenção no sábado" {
		t.Errorf("no anexo: %s", s)
	}
	if s := avisosDaMaquina(t, h, b); s != "Manutenção no sábado" {
		t.Errorf("na sede: %s", s)
	}
	if r := envia(h, "POST", protocol.SelfServiceNoticesPath, a, []byte(`{"account":""}`)); r.Code != http.StatusBadRequest {
		t.Errorf("sem conta: %d", r.Code)
	}
	// A loja traz os mesmos avisos.
	var cat protocol.SelfServiceCatalog
	body, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
	_ = json.Unmarshal(envia(h, "POST", protocol.SelfServiceCatalogPath, a, body).Body.Bytes(), &cat)
	if len(cat.Notices) != 2 || cat.Notices[0].Level != protocol.NoticeWarn {
		t.Errorf("loja: %+v", cat.Notices)
	}
	p := ver(sessaoAdmin, "?predio=ANEXO+EXEMPLO&texto=rascunho+%3Cb%3E")
	for _, quer := range []string{"A internet do anexo &lt;caiu&gt;", "Anexo Exemplo", "todos os computadores", "rascunho &lt;b&gt;</textarea>", `value="ANEXO EXEMPLO" selected`, "valendo", ">1 hora<", ">24 horas<", ">3 dias<"} {
		if !strings.Contains(p, quer) {
			t.Errorf("página sem %q", quer)
		}
	}
	if !strings.Contains(pagina(h, "GET", "/painel/atendimento", sessaoTeste, nil).Body.String(), "(2 valendo)") {
		t.Error("a fila diz quantos valem")
	}
	if r := pagina(h, "POST", "/painel/avisos/2/encerrar", sessaoAdmin, url.Values{}); r.Code != http.StatusSeeOther {
		t.Errorf("encerrar: %d", r.Code)
	}
	if s := avisosDaMaquina(t, h, a); s != "Manutenção no sábado" || !strings.Contains(ver(sessaoTeste, ""), "encerrado por thyago") {
		t.Errorf("encerrado: %s", s)
	}
	pagina(h, "POST", "/painel/avisos/2/encerrar", sessaoAdmin, url.Values{}) // de novo: nada
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "aviso.encerrar"}); len(ev) != 1 {
		t.Errorf("trilha: %d", len(ev))
	}
	for i := range 20 {
		publica(sessaoAdmin, fmt.Sprintf("aviso número %d", i), "", "info", "1")
	}
	if l, _ := st.ActiveUserNotices(ctx, time.Now()); len(l) != 10 {
		t.Errorf("teto: %d", len(l))
	}
	if s := avisosDaMaquina(t, h, a); strings.Count(s, "|") != protocol.MaxNotices-1 {
		t.Errorf("a Central não vira um mural: %s", s)
	}
}

// Três pessoas do mesmo prédio, o mesmo assunto: a fila diz que parece um problema só, com o
// aviso já endereçado para o admin.
func TestPedidosParecidosNaFila(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t, api.WithSettings(parametrosFixos{api.HelpKey: api.HelpNoDiag}))
	noPredio(t, st, map[string]string{maqWin: "ANEXO EXEMPLO"})
	fila := func(sessao string) string { return pagina(h, "GET", "/painel/atendimento", sessao, nil).Body.String() }
	for i, quem := range []string{"ana", "bia", "caio"} {
		if strings.Contains(fila(sessaoAdmin), "Parece um problema só") {
			t.Fatalf("com %d pedidos", i)
		}
		if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Account: quem, Category: "internet", Text: "sem rede", CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	b := fila(sessaoAdmin)
	if !strings.Contains(b, "3 pedidos de “Internet ou rede” em Anexo Exemplo na última hora") || !strings.Contains(b, `href="/painel/avisos?nivel=atencao&amp;predio=ANEXO&#43;EXEMPLO"`) {
		t.Error("o quadro, com o link do aviso")
	}
	if b := fila(sessaoTeste); !strings.Contains(b, "Parece um problema só") || strings.Contains(b, "Avisar quem usa") {
		t.Error("a leitura vê, sem o link")
	}
}

// /avisos no robô: publicar pede o texto e o código; encerrar, o código.
func TestAvisosNoRobo(t *testing.T) {
	ctx := context.Background()
	r := novoRobo(t)
	l := r.diz(t, "/avisos")
	if s := tgTexto(l); !strings.Contains(s, "Nenhum aviso valendo") {
		t.Fatalf("%s", s)
	}
	b := tgBotao(l, "Publicar para todos")
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Vai como thyago.") {
		t.Errorf("%s", s)
	}
	r.diz(t, "A internet <caiu>")
	if l, _ := r.st.ActiveUserNotices(ctx, time.Now()); len(l) != 0 {
		t.Error("nada antes do código")
	}
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Publicado por thyago para todos os computadores, por 4 horas") {
		t.Fatalf("%s", s)
	}
	l = r.diz(t, "/avisos")
	if s := tgTexto(l); !strings.Contains(s, "A internet <caiu>") || !strings.Contains(s, "todos os computadores") {
		t.Errorf("%s", s)
	}
	b = tgBotao(l, "Encerrar: A internet")
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Encerrar como thyago?") {
		t.Errorf("%s", s)
	}
	r.toca(t, "c:"+strings.TrimPrefix(b, "a:"))
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 1))); !strings.Contains(s, "Encerrado por thyago") {
		t.Errorf("%s", s)
	}
	if l, _ := r.st.ActiveUserNotices(ctx, time.Now()); len(l) != 0 {
		t.Error("encerrado")
	}
	if ev, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "aviso.publicar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "via Telegram") {
		t.Errorf("trilha: %+v", ev)
	}
}

// O aviso para um prédio só: a lista com quantos computadores, a busca pelo nome sem acento, e o que
// fica no banco e na trilha.
func TestAvisoDeUmPredioNoRobo(t *testing.T) {
	ctx := t.Context()
	vazio := novoRobo(t)
	if s := tgTexto(vazio.toca(t, tgBotao(vazio.diz(t, "/avisos"), "Publicar para um prédio"))); !strings.Contains(s, "importe o patrimônio") {
		t.Errorf("sem patrimônio: %s", s)
	}
	r := novoRobo(t)
	parquePorPredio(t, r.st)
	l := r.toca(t, tgBotao(r.diz(t, "/avisos"), "Publicar para um prédio"))
	if s := tgTexto(l); !strings.Contains(s, "Aviso para qual prédio?") || tgBotao(l, "Predio Sede (5)") == "" || tgBotao(l, "Forum Geral (2)") == "" {
		t.Fatalf("lista: %+v", l)
	}
	if tgBotao(l, "Anexo Vazio") != "" {
		t.Error("prédio sem computador não entra")
	}
	if s := tgTexto(r.diz(t, "/avisos torre")); !strings.Contains(s, "Nenhum prédio com “torre” no nome") {
		t.Errorf("%s", s)
	}
	l = r.diz(t, "/avisos fórum")
	if tgBotao(l, "Predio Sede") != "" {
		t.Error("a busca não filtrou")
	}
	b := tgBotao(l, "Forum Geral (2)")
	if s := tgTexto(r.toca(t, b)); !strings.Contains(s, "Aviso para Forum Geral, por 4 horas") {
		t.Errorf("%s", s)
	}
	r.diz(t, "Sem internet no fórum")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Publicado por thyago para Forum Geral, por 4 horas") {
		t.Fatalf("%s", s)
	}
	if l, _ := r.st.ActiveUserNotices(ctx, time.Now()); len(l) != 1 || l[0].Building != "FORUM GERAL" {
		t.Errorf("%+v", l)
	}
	if ev, _ := r.st.AuditEvents(ctx, store.AuditFilter{Action: "aviso.publicar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "Forum Geral") {
		t.Errorf("trilha: %+v", ev)
	}
}
