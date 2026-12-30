package api_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

func destino(r *httptest.ResponseRecorder) string {
	s, _ := url.QueryUnescape(r.Header().Get("Location"))
	return s
}

func TestConversaPeloPainel(t *testing.T) {
	ctx := context.Background()
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	ehWindows(t, st, maqWin)
	abreSessaoDe(t, st, sessaoN1, "ana.souza", panel.RoleSupport)
	maq := "/painel/maquinas/" + maqWin
	pede := func(sessao, onde string, f url.Values) *httptest.ResponseRecorder {
		t.Helper()
		return pagina(h, "POST", onde, sessao, f)
	}
	resumo := func(sessao string) string { return pagina(h, "GET", maq, sessao, nil).Body.String() }
	oi := url.Values{"mensagem": {"Bom dia! <b>Sou da TI</b>."}}

	// O agente anterior: o cartão diz e aponta o recado; o pedido direto é recusado.
	if b := resumo(sessaoN1); !strings.Contains(b, "ainda não tem a conversa") || strings.Contains(b, maq+`/conversa"`) {
		t.Error("com o agente anterior")
	}
	if l := destino(pede(sessaoN1, maq+"/conversa", oi)); !strings.Contains(l, "ainda não tem a conversa") || !strings.HasSuffix(l, "#conversa") {
		t.Errorf("agente anterior: %s", l)
	}
	chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk)
	if b := resumo(sessaoN1); !strings.Contains(b, maq+`/conversa"`) || !strings.Contains(b, "não havia ninguém") {
		t.Error("sem o formulário")
	}
	if strings.Contains(resumo(sessaoTeste), `id="conversa"`) {
		t.Error("quem só lê vê o cartão")
	}
	if r := pede(sessaoTeste, maq+"/conversa", oi); r.Code != http.StatusForbidden {
		t.Errorf("quem só lê abriu: %d", r.Code)
	}
	for quer, f := range map[string]url.Values{"preencha": {"mensagem": {"  "}}, "caracteres": {"mensagem": {strings.Repeat("a", protocol.MaxTalkText+1)}},
		"conta escolhida": {"mensagem": {"Oi"}, "conta": {"a\\b\\c"}}} {
		if l := destino(pede(sessaoN1, maq+"/conversa", f)); !strings.Contains(l, quer) {
			t.Errorf("quero %q: %s", quer, l)
		}
	}
	r := pede(sessaoN1, maq+"/conversa", oi)
	conversa := destino(r)
	if r.Code != http.StatusSeeOther || !regexp.MustCompile(`^/painel/conversas/\d+$`).MatchString(conversa) {
		t.Fatalf("%d %s", r.Code, conversa)
	}
	if l := destino(pede(sessaoAdmin, maq+"/conversa", oi)); !strings.Contains(l, "já há uma conversa aberta") {
		t.Errorf("duas: %s", l)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "conversa.abrir"}); len(ev) != 1 || ev[0].Username != "ana.souza" || strings.Contains(ev[0].Detail, "Bom dia") {
		t.Errorf("trilha: %+v", ev)
	}

	// A página de fora, a de dentro e a política de cada uma.
	r = pagina(h, "GET", conversa, sessaoN1, nil)
	if b := r.Body.String(); !strings.Contains(b, conversa+`/mensagens"`) || !strings.Contains(b, conversa+`/dizer"`) || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-src 'self'") ||
		!strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") {
		t.Errorf("a página: %s", r.Header().Get("Content-Security-Policy"))
	}
	r = pagina(h, "GET", conversa+"/mensagens", sessaoN1, nil)
	b := r.Body.String()
	if r.Header().Get("X-Frame-Options") != "SAMEORIGIN" || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Errorf("a de dentro: %v", r.Header())
	}
	if !strings.Contains(b, "&lt;b&gt;Sou da TI") || !strings.Contains(b, "Chamando quem está") || !strings.Contains(b, `http-equiv="refresh"`) {
		t.Errorf("mensagens: %s", b)
	}
	if b := pagina(h, "GET", conversa, sessaoAdmin, nil).Body.String(); strings.Contains(b, conversa+`/dizer"`) || !strings.Contains(b, "Só ana.souza escreve") {
		t.Error("quem não abriu tem onde escrever")
	}
	if l := destino(pede(sessaoAdmin, conversa+"/dizer", oi)); !strings.Contains(l, "quem está conversando é ana.souza") {
		t.Errorf("outro escreveu: %s", l)
	}
	for _, c := range []string{conversa, conversa + "/mensagens"} {
		if r := pagina(h, "GET", c, sessaoTeste, nil); r.Code != http.StatusForbidden {
			t.Errorf("%s para quem só lê: %d", c, r.Code)
		}
	}
	for _, c := range []string{"/painel/conversas/0", "/painel/conversas/x", "/painel/conversas/9999", "/painel/conversas/9999/mensagens"} {
		if r := pagina(h, "GET", c, sessaoN1, nil); r.Code != http.StatusNotFound {
			t.Errorf("%s: %d", c, r.Code)
		}
	}

	// A página de dentro espera a novidade: a pessoa escreve, e ela volta na hora.
	id := int64(0)
	fmt.Sscanf(conversa, "/painel/conversas/%d", &id)
	marca := func(b string) string {
		m := regexp.MustCompile(`visto=([0-9a-f-]+)`).FindStringSubmatch(b)
		if m == nil {
			t.Fatalf("sem marca: %s", b)
		}
		return m[1]
	}
	volta := make(chan string, 1)
	go func() { volta <- pagina(h, "GET", conversa+"/mensagens?visto="+marca(b), sessaoN1, nil).Body.String() }()
	select {
	case <-volta:
		t.Error("voltou sem novidade")
	case <-time.After(1500 * time.Millisecond):
	}
	if v, c := conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, DisplayName: "Ana Souza", Action: protocol.TalkSay, Text: "Pode sim"}); c != 200 || len(v.Lines) != 2 {
		t.Fatal(c, v)
	}
	select {
	case b = <-volta:
	case <-time.After(5 * time.Second):
		t.Fatal("a mensagem da pessoa não apareceu")
	}
	if !strings.Contains(b, "Pode sim") || !strings.Contains(b, "Conversando com Ana Souza (EXEMPLO\\ana.souza)") {
		t.Errorf("%s", b)
	}
	if b := resumo(sessaoAdmin); !strings.Contains(b, "ana.souza está conversando com Ana Souza") {
		t.Error("o cartão com a conversa de outra pessoa")
	}
	if b := resumo(sessaoN1); !strings.Contains(b, "Você tem uma conversa aberta aqui") {
		t.Error("o cartão com a própria conversa")
	}
	if l := destino(pede(sessaoN1, conversa+"/dizer", url.Values{"mensagem": {"Reinicie, por favor"}})); l != conversa {
		t.Errorf("dizer: %s", l)
	}

	// Chamar a atenção: só quem conversa, com intervalo; a Central recebe a contagem, e o painel diz quando a pessoa percebeu.
	if b := pagina(h, "GET", conversa, sessaoN1, nil).Body.String(); !strings.Contains(b, conversa+`/chamar"`) {
		t.Error("sem o botão de chamar a atenção")
	}
	if b := pagina(h, "GET", conversa, sessaoAdmin, nil).Body.String(); strings.Contains(b, conversa+`/chamar"`) {
		t.Error("o botão para quem não está na conversa")
	}
	if l := destino(pede(sessaoAdmin, conversa+"/chamar", nil)); !strings.Contains(l, "quem está conversando é ana.souza") {
		t.Errorf("outra pessoa chamou: %s", l)
	}
	if r := pede(sessaoTeste, conversa+"/chamar", nil); r.Code != http.StatusForbidden {
		t.Errorf("quem só lê chamou: %d", r.Code)
	}
	if l := destino(pede(sessaoN1, conversa+"/chamar", nil)); l != conversa {
		t.Errorf("chamar: %s", l)
	}
	if b := pagina(h, "GET", conversa+"/mensagens", sessaoN1, nil).Body.String(); !strings.Contains(b, "Chamando a atenção de Ana Souza") {
		t.Errorf("depois de chamar: %s", b)
	}
	if l := destino(pede(sessaoN1, conversa+"/chamar", nil)); l != conversa+"?espere=1" || strings.Count(pagina(h, "GET", l, sessaoN1, nil).Body.String(), "Espere 15 segundos") != 1 {
		t.Errorf("chamar de novo, em seguida: %s", l)
	}
	if v, c := conversaNoAgente(t, h, cred, protocol.TalkRequest{ID: id, Account: contaAna, Action: protocol.TalkSeen}); c != 200 || v.Nudges != 1 {
		t.Errorf("na Central: %d %+v", c, v)
	}
	if b := pagina(h, "GET", conversa+"/mensagens", sessaoN1, nil).Body.String(); !strings.Contains(b, "Conversando com Ana Souza") {
		t.Errorf("depois que ela percebeu: %s", b)
	}
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "conversa.chamar"}); len(ev) != 1 || ev[0].Username != "ana.souza" {
		t.Errorf("trilha de chamar a atenção: %+v", ev)
	}

	// Resolvida sem acessar.
	if l := destino(pede(sessaoN1, conversa+"/encerrar", url.Values{"como": {"resolvida"}})); l != conversa {
		t.Errorf("encerrar: %s", l)
	}
	if b := pagina(h, "GET", conversa+"/mensagens?visto=x", sessaoN1, nil).Body.String(); !strings.Contains(b, "resolvida sem acessar") || strings.Contains(b, "refresh") {
		t.Errorf("no fim: %s", b)
	}
	if l := destino(pede(sessaoN1, conversa+"/dizer", oi)); !strings.Contains(l, "já acabou") {
		t.Errorf("depois do fim: %s", l)
	}
	pede(sessaoAdmin, conversa+"/encerrar", nil)
	if ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "conversa.encerrar"}); len(ev) != 1 || !strings.Contains(ev[0].Detail, "resolvida sem acessar") || !strings.Contains(ev[0].Detail, "1 mensagem") {
		t.Errorf("trilha do fim: %+v", ev)
	}
	if b := resumo(sessaoN1); !strings.Contains(b, "Conversas dos últimos 30 dias") || !strings.Contains(b, conversa) || !strings.Contains(b, "Começar uma conversa") {
		t.Error("o histórico no cartão")
	}
}

// Cada conversa abre uma página na tela de alguém: há um teto por hora.
func TestConversaTetoPorHora(t *testing.T) {
	h, st, _ := ambientePaginas(t)
	cred := credencialDe(t, st, maqWin)
	chamadaNoCheckin(t, h, cred, protocol.CapabilityTalk)
	maq := "/painel/maquinas/" + maqWin + "/conversa"
	for i := range 31 {
		l := destino(pagina(h, "POST", maq, sessaoAdmin, url.Values{"mensagem": {"Oi"}}))
		if i == 30 {
			if !strings.Contains(l, "na última hora") {
				t.Errorf("a trigésima primeira: %s", l)
			}
			break
		}
		if !strings.HasPrefix(l, "/painel/conversas/") {
			t.Fatalf("%d: %s", i, l)
		}
		pagina(h, "POST", l+"/encerrar", sessaoAdmin, nil)
	}
}
