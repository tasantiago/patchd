package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/thirdparty"
)

const contaAna = `EXEMPLO\ana.souza`

func pedeAjuda(t *testing.T, h http.Handler, cred, conta, assunto, texto string) protocol.SelfServiceResponse {
	t.Helper()
	b, _ := json.Marshal(protocol.SelfServiceHelp{SelfServiceUser: protocol.SelfServiceUser{Account: conta}, Category: assunto, Text: texto, Contact: " ramal  12 "})
	r := envia(h, "POST", protocol.SelfServiceHelpPath, cred, b)
	if r.Code != http.StatusOK {
		t.Fatalf("ajuda: %d %s", r.Code, r.Body)
	}
	var out protocol.SelfServiceResponse
	if err := json.Unmarshal(r.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// ajudaNaCentral: a aba Ajuda, como o agente a recebe com a loja.
func ajudaNaCentral(t *testing.T, h http.Handler, cred, conta string) *protocol.SelfServiceHelpState {
	t.Helper()
	b, _ := json.Marshal(protocol.SelfServiceUser{Account: conta})
	r := envia(h, "POST", protocol.SelfServiceCatalogPath, cred, b)
	var c protocol.SelfServiceCatalog
	if err := json.Unmarshal(r.Body.Bytes(), &c); err != nil || r.Code != http.StatusOK {
		t.Fatalf("loja: %d %s", r.Code, r.Body)
	}
	return c.Help
}

func comLoja(t *testing.T) []api.Option {
	t.Helper()
	m, err := thirdparty.Default()
	if err != nil {
		t.Fatal(err)
	}
	_, priv, _ := jobs.GenerateKey()
	return []api.Option{api.WithJobKey(priv), api.WithContent(t.TempDir(), nil), api.WithThirdPartyManifest(thirdparty.NewLive(m))}
}

// Do pedido à solução: desligado, recusa; ligado, o pedido chega com o diagnóstico; a TI assume,
// anota, responde, encaminha e resolve; a pessoa vê só o que é dela; duplicado e demais, não.
func TestPedirAjuda(t *testing.T) {
	ctx := context.Background()
	par := parametrosFixos{}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	_ = st.SetMachineCapabilities(ctx, maqWin, []string{protocol.CapabilityDiagnose})
	const fila = "/painel/atendimento"
	ver := func(u, sessao string) string {
		t.Helper()
		r := pagina(h, "GET", u, sessao, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("%s: %d", u, r.Code)
		}
		return r.Body.String()
	}
	faz := func(acao, texto string) string {
		loc, _ := url.QueryUnescape(pagina(h, "POST", fila+"/1/acao", sessaoAdmin, url.Values{"acao": {acao}, "texto": {texto}}).Header().Get("Location"))
		return loc
	}
	if s := ajudaNaCentral(t, h, cred, contaAna); s != nil {
		t.Error("desligado, a aba não existe")
	}
	if r := pedeAjuda(t, h, cred, contaAna, "internet", "sem rede"); r.Status != protocol.SelfServiceRefused || !strings.Contains(r.Message, "não recebe") {
		t.Fatalf("desligado: %+v", r)
	}
	if b := ver(fila, sessaoAdmin); !strings.Contains(b, "desligados") {
		t.Error("a tela diz que está desligado")
	}
	par[api.HelpKey] = api.HelpOn
	r := pedeAjuda(t, h, cred, contaAna, "internet", "Nada abre <b>desde cedo</b>\r\nnem o e-mail")
	if r.Status != protocol.SelfServiceHelpOpened || r.HelpID != 1 {
		t.Fatalf("%+v", r)
	}
	l, _ := st.Jobs(ctx, maqWin, 10)
	if len(l) != 1 || l[0].Type != jobs.TypeDiagnose || l[0].CreatedBy != "pedido de ajuda nº 1" {
		t.Errorf("diagnóstico automático: %+v", l)
	}
	if r := pedeAjuda(t, h, cred, contaAna, "internet", "Nada abre <b>desde cedo</b>\nnem o e-mail"); r.Status != protocol.SelfServiceRefused {
		t.Error("repetido")
	}
	for _, x := range []string{"segundo pedido", "terceiro pedido"} {
		pedeAjuda(t, h, cred, contaAna, "outro", x)
	}
	if r := pedeAjuda(t, h, cred, contaAna, "outro", "quarto pedido"); !strings.Contains(r.Message, "Já há 3 pedidos") {
		t.Errorf("limite: %+v", r)
	}
	bad, _ := json.Marshal(protocol.SelfServiceHelp{SelfServiceUser: protocol.SelfServiceUser{Account: contaAna}, Category: "apagar", Text: "texto bom"})
	if r := envia(h, "POST", protocol.SelfServiceHelpPath, cred, bad); r.Code != http.StatusBadRequest || !strings.Contains(r.Body.String(), "invalid_help") {
		t.Errorf("assunto inventado: %d", r.Code)
	}

	b := ver(fila, sessaoTeste)
	for _, quer := range []string{"nº 1", "Internet ou rede", "Nada abre &lt;b&gt;desde cedo&lt;/b&gt; nem o e-mail", "esperando a TI", `title="pedidos de ajuda que ninguém assumiu">3<`} {
		if !strings.Contains(b, quer) {
			t.Errorf("fila sem %q", quer)
		}
	}
	b = ver(fila+"/1", sessaoTeste)
	if strings.Contains(b, "/acao") || !strings.Contains(b, "ramal 12") || !strings.Contains(b, "se atualiza sozinha") {
		t.Error("a leitura vê o pedido, sem os botões")
	}
	if r := pagina(h, "POST", fila+"/1/acao", sessaoTeste, url.Values{"acao": {"assumir"}}); r.Code != http.StatusForbidden {
		t.Errorf("leitura: %d", r.Code)
	}
	if b := ver("/painel/maquinas/"+maqWin, sessaoTeste); !strings.Contains(b, "Pedido de ajuda nº 1") {
		t.Error("a página da máquina avisa")
	}
	// O diagnóstico chega: o resumo entra no pedido.
	if err := st.SaveDiagnosis(ctx, store.MachineDiagnosis{JobID: l[0].ID, MachineID: maqWin, By: "x", ReceivedAt: time.Now(), Data: *diagnosticoRuim()}); err != nil {
		t.Fatal(err)
	}
	if b := ver(fila+"/1", sessaoAdmin); !strings.Contains(b, "Diagnóstico do computador") || !strings.Contains(b, `class="diag-resumo`) || strings.Contains(b, "se atualiza sozinha") {
		t.Error("diagnóstico no pedido")
	}

	if loc := faz(helpdesk.Reply, ""); !strings.Contains(loc, "escreva o texto") {
		t.Error(loc)
	}
	for _, x := range [][2]string{{helpdesk.Take, ""}, {helpdesk.Note, "cabo <solto>"}, {helpdesk.Reply, "Vou aí às 14h"}, {helpdesk.Escalate, "troquei o cabo"}} {
		if loc := faz(x[0], x[1]); !strings.Contains(loc, "feito=1") {
			t.Errorf("%s: %s", x[0], loc)
		}
	}
	b = ver(fila+"/1?feito=1", sessaoAdmin)
	for _, quer := range []string{"cabo &lt;solto&gt;", "só a TI vê", "Vou aí às 14h", "encaminhou ao N2", "Feito: você encaminhou ao N2", "Devolver ao N1"} {
		if !strings.Contains(b, quer) {
			t.Errorf("pedido sem %q", quer)
		}
	}
	if b := ver(fila+"?ver=n2", sessaoTeste); !strings.Contains(b, "nº 1") || strings.Contains(b, "nº 2") {
		t.Error("fila do N2")
	}
	// A Central: a pessoa vê a resposta, e não a nota.
	par[api.HelpNoteKey] = "Urgente? Ramal 9999."
	cat := func(conta string) *protocol.SelfServiceHelpState { return ajudaNaCentral(t, h, cred, conta) }
	if s := cat(`exemplo\ANA.SOUZA`); len(s.Tickets) != 3 || s.Tickets[2].Reply != "Vou aí às 14h" || s.Note != "Urgente? Ramal 9999." {
		t.Errorf("Central: %+v", s)
	}
	if s := cat(`EXEMPLO\bia`); len(s.Tickets) != 0 {
		t.Errorf("de outra pessoa: %+v", s)
	}
	if loc := faz(helpdesk.Resolve, "Cabo trocado."); !strings.Contains(loc, "feito=1") {
		t.Error(loc)
	}
	if b := ver(fila+"?ver=encerrados&q=ana", sessaoTeste); !strings.Contains(b, "nº 1") || !strings.Contains(b, "resolvido") {
		t.Error("encerrados")
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "ajuda.atender"}); len(ev) != 5 {
		t.Errorf("trilha: %d", len(ev))
	}
	// Quem pediu encerra só o que é dela.
	fecha := func(conta string, id int64) string {
		b, _ := json.Marshal(protocol.SelfServiceHelpClose{SelfServiceUser: protocol.SelfServiceUser{Account: conta}, ID: id})
		return envia(h, "POST", protocol.SelfServiceHelpClosePath, cred, b).Body.String()
	}
	if s := fecha(`EXEMPLO\bia`, 2); !strings.Contains(s, "não existe") {
		t.Error("encerrou o de outra pessoa", s)
	}
	if s := fecha(contaAna, 1); !strings.Contains(s, "já foi encerrado") {
		t.Error(s)
	}
	if s := fecha(contaAna, 2); !strings.Contains(s, protocol.SelfServiceHelpCancelled) {
		t.Error(s)
	}
	for _, u := range []string{fila + "/9999", fila + "/x"} {
		if r := pagina(h, "GET", u, sessaoAdmin, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", u, r.Code)
		}
	}
}

// A conversa: a pessoa responde, a fila mostra que ela espera; resolvido, ela diz que não
// resolveu e o pedido volta para quem estava com ele; só o próprio pedido, sem repetir, com teto.
func TestConversaDoPedido(t *testing.T) {
	ctx := context.Background()
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	agora := time.Now().UTC()
	responde := func(conta string, id int64, texto string) (int, string) {
		b, _ := json.Marshal(protocol.SelfServiceHelpReply{SelfServiceUser: protocol.SelfServiceUser{Account: conta}, ID: id, Text: texto})
		r := envia(h, "POST", protocol.SelfServiceHelpReplyPath, cred, b)
		return r.Code, r.Body.String()
	}
	ti := func(acao, texto string) {
		t.Helper()
		if loc := pagina(h, "POST", "/painel/atendimento/1/acao", sessaoAdmin, url.Values{"acao": {acao}, "texto": {texto}}).Header().Get("Location"); !strings.Contains(loc, "feito=1") {
			t.Fatalf("%s: %s", acao, loc)
		}
	}
	pedeAjuda(t, h, cred, contaAna, "impressora", "não imprime")
	pedeAjuda(t, h, cred, contaAna, "lento", "muito lento")
	if _, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maqWin, Account: "x", Category: "outro", Text: "mais antigo", CreatedAt: agora.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	x, _, _, _ := st.HelpTicket(ctx, 3)
	n, ev, _ := helpdesk.Apply(x, helpdesk.Take, "bia", "", agora)
	_ = st.SaveHelpTicket(ctx, n, ev)
	ti(helpdesk.Reply, "Qual impressora?")
	if s := ajudaNaCentral(t, h, cred, contaAna).Tickets[1]; !s.CanReply || len(s.Talk) != 1 || s.Talk[0].By != "thyago" {
		t.Errorf("Central: %+v", s)
	}
	if c, s := responde(contaAna, 1, " a do <corredor> "); c != 200 || !strings.Contains(s, protocol.SelfServiceHelpAnswered) {
		t.Fatalf("%d %s", c, s)
	}
	for quer, r := range map[string][2]any{"já foi enviada": {contaAna, int64(1)}, "não existe": {`EXEMPLO\bia`, int64(1)}} {
		if _, s := responde(r[0].(string), r[1].(int64), "a do <corredor>"); !strings.Contains(s, quer) {
			t.Errorf("%s: %s", quer, s)
		}
	}
	if _, s := responde(contaAna, 99, "oi oi"); !strings.Contains(s, "não existe") {
		t.Error(s)
	}
	if c, _ := responde(contaAna, 1, "."); c != http.StatusBadRequest {
		t.Errorf("curta: %d", c)
	}
	s := ajudaNaCentral(t, h, cred, contaAna).Tickets[1]
	if s.Reply != "Qual impressora?" || len(s.Talk) != 2 || s.Talk[1].By != "" || s.Talk[1].Text != "a do <corredor>" {
		t.Errorf("a resposta da TI continua sendo a da TI: %+v", s)
	}
	b := pagina(h, "GET", "/painel/atendimento", sessaoTeste, nil).Body.String()
	if strings.Count(b, "a pessoa respondeu") != 1 || !strings.Contains(b, "1 com resposta da pessoa") {
		t.Error("a fila diz quem espera")
	}
	if i, j, k := strings.Index(b, "nº 2"), strings.Index(b, "nº 1"), strings.Index(b, "nº 3"); i < 0 || !(i < j && j < k) {
		t.Errorf("ordem: sem ninguém, com resposta, o resto: %d %d %d", i, j, k)
	}
	if b := pagina(h, "GET", "/painel/atendimento/1", sessaoTeste, nil).Body.String(); !strings.Contains(b, "a do &lt;corredor&gt;") || strings.Count(b, `class="pessoa"`) != 2 {
		t.Error("o histórico mostra de quem é cada linha")
	}

	ti(helpdesk.Resolve, "Troquei o cabo")
	if c, s := responde(contaAna, 1, "continua sem imprimir"); c != 200 || !strings.Contains(s, "voltou para a equipe") {
		t.Fatalf("%d %s", c, s)
	}
	if x, _, _, _ := st.HelpTicket(ctx, 1); x.State != protocol.HelpAttending || x.Assigned != "thyago" || x.ClosedAt != nil {
		t.Errorf("volta para quem estava: %+v", x)
	}
	// Com os pedidos desligados, a conversa aberta termina, mas nada volta.
	ti(helpdesk.Resolve, "Agora sim")
	par[api.HelpKey] = api.HelpOff
	if _, s := responde(contaAna, 1, "ainda não"); !strings.Contains(s, "não recebe mais") {
		t.Error(s)
	}
	par[api.HelpKey] = api.HelpNoDiag
	for i := range protocol.MaxHelpAnswers {
		x, _, _, _ := st.HelpTicket(ctx, 2)
		n, ev, err := helpdesk.AnswerByUser(x, strings.Repeat("x", i+2), agora)
		if err != nil || st.SaveHelpTicket(ctx, n, ev) != nil {
			t.Fatal(err)
		}
	}
	if _, s := responde(contaAna, 2, "mais uma"); !strings.Contains(s, "mensagens demais") {
		t.Error(s)
	}
	if s := ajudaNaCentral(t, h, cred, contaAna).Tickets[0]; len(s.Talk) != protocol.MaxHelpTalk {
		t.Errorf("a Central mostra as últimas: %d", len(s.Talk))
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "ajuda.responder"}); len(ev) != 2 || strings.Contains(ev[0].Detail, "imprimir") {
		t.Errorf("trilha, sem o texto: %+v", ev)
	}
}

// A conta sem domínio (Mac, Linux) é só daquela máquina.
func TestAjudaDeContaLocal(t *testing.T) {
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	a, b := credencialDe(t, st, maqWin), credencialDe(t, st, "outra-0001")
	if r := pedeAjuda(t, h, a, "ana", "lento", "muito lento"); r.HelpID != 1 {
		t.Fatalf("%+v", r)
	}
	if s := ajudaNaCentral(t, h, b, "ana"); len(s.Tickets) != 0 {
		t.Error("a ana de outro computador é outra pessoa")
	}
	x, _ := json.Marshal(protocol.SelfServiceHelpClose{SelfServiceUser: protocol.SelfServiceUser{Account: "ana"}, ID: 1})
	if s := envia(h, "POST", protocol.SelfServiceHelpClosePath, b, x).Body.String(); !strings.Contains(s, "não existe") {
		t.Error(s)
	}
}

// No Telegram: o canal avisa uma vez, com o botão que abre o pedido no privado; assumir não pede
// código; responder pede texto e código; a fila.
func TestPedirAjudaNoRobo(t *testing.T) {
	defer api.SetTelegramResultsEvery(0)()
	ctx := context.Background()
	par := parametrosFixos{api.HelpKey: api.HelpNoDiag}
	r := novoRobo(t, api.WithSettings(par))
	cred := credencialDe(t, r.st, maqWin)
	ehWindows(t, r.st, maqWin)
	if s := tgTexto(r.diz(t, "/atendimentos")); !strings.Contains(s, "Nenhum pedido") {
		t.Errorf("%s", s)
	}
	pedeAjuda(t, r.h, cred, contaAna, "impressora", "Não imprime <nada>")
	fila := r.diz(t, "/atendimentos")
	if s := tgTexto(fila); !strings.Contains(s, "nº 1 · Impressora") {
		t.Errorf("fila:\n%s", s)
	}
	um := r.toca(t, tgBotao(fila, "nº 1"))
	if s := tgTexto(um); !strings.Contains(s, "Não imprime <nada>") || !strings.Contains(s, "ramal 12") || !strings.Contains(s, "🖥 vm") {
		t.Errorf("pedido:\n%s", s)
	}
	assumir := tgBotao(um, "Assumir")
	if !strings.HasPrefix(assumir, "m:") {
		t.Fatalf("assumir: %q", assumir)
	}
	depois := r.toca(t, assumir)
	if s := tgTexto(depois); !strings.Contains(s, "com thyago") {
		t.Errorf("assumido:\n%s", s)
	}
	if tgBotao(depois, "✋ Assumir") != "" {
		t.Error("já está comigo")
	}
	// Responder: confirmar, texto, código.
	resp := tgBotao(depois, "Responder à pessoa")
	if s := tgTexto(r.toca(t, resp)); !strings.Contains(s, "Responder como thyago?") {
		t.Errorf("%s", s)
	}
	r.toca(t, "c:"+strings.TrimPrefix(resp, "a:"))
	if x, _, _, _ := r.st.HelpTicket(ctx, 1); x.State != protocol.HelpAttending {
		t.Error("nada antes do código")
	}
	r.diz(t, "Reiniciei a fila, tente agora")
	if s := tgTexto(r.diz(t, codigoAgora(r.segredo, 0))); !strings.Contains(s, "Feito: thyago respondeu o pedido nº 1") {
		t.Errorf("resposta:\n%s", s)
	}
	_, evs, _, _ := r.st.HelpTicket(ctx, 1)
	if e := evs[len(evs)-1]; e.Kind != helpdesk.Reply || e.Text != "Reiniciei a fila, tente agora" || !e.Public || e.By != "thyago" {
		t.Errorf("%+v", e)
	}
}
