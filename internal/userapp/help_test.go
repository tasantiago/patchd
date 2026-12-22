package userapp

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A aba Pedir ajuda: só com o servidor que recebe; o formulário; o texto não aceito volta; os
// pedidos com a resposta escapada; a página não se recarrega sozinha enquanto a pessoa escreve.
func TestAjudaNaCentral(t *testing.T) {
	loja := lojaDeTeste(7) // uma instalação em andamento: as outras abas se recarregam
	c := &canal{loja: loja}
	var enviadas []localapi.Request
	resposta := localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpOpened, HelpID: 9, Message: "Pedido nº 9 enviado."}}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpHelp || r.Op == localapi.OpHelpClose || r.Op == localapi.OpHelpReply {
			enviadas = append(enviadas, r)
			return resposta, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); strings.Contains(pg, "Pedir ajuda") || !strings.Contains(pg, "Atualizações para você") {
		t.Error("servidor que não recebe: sem a aba")
	}
	agora := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	loja.Catalog.Help = &protocol.SelfServiceHelpState{Note: "Urgente? Ramal <9999>.", Tickets: []protocol.SelfServiceHelpView{
		{ID: 5, Category: "impressora", Text: "não imprime\nnada", State: protocol.HelpAttending, By: "bia", Reply: "Já <b>vou</b>", CreatedAt: agora},
		{ID: 4, Category: "lento", Text: "lento", State: protocol.HelpDone, Reply: "Troquei o disco", CreatedAt: agora, CanRate: true}}}
	w := get(a, a.base()+"?aba=ajuda")
	pg := w.Body.String()
	for _, quer := range []string{"Urgente? Ramal &lt;9999&gt;.", "Impressora", "não imprime\nnada", "Resposta da TI: Já &lt;b&gt;vou&lt;/b&gt;", "com bia", "Já resolveu, pode encerrar", "Pedidos anteriores",
		`name="assunto"`, `value="suspeito"`, "Nunca escreva sua senha", `title="a TI respondeu"`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}
	if w.Header().Get("Refresh") != "" {
		t.Error("recarregar apagaria o texto")
	}
	if strings.Count(pg, `action="ajuda-avaliar"`) != 1 || !strings.Contains(pg, "Como foi o atendimento?") {
		t.Error("só o resolvido se avalia")
	}
	if strings.Count(pg, `action="ajuda-encerrar"`) != 1 {
		t.Error("só o aberto se encerra")
	}
	origem := "http://127.0.0.1:5555"
	form := url.Values{"assunto": {"internet"}, "texto": {"  sem rede <x>\r\n"}, "contato": {"ramal 1"}}
	if w := post(a, a.base()+"ajuda", form, "http://exemplo.invalid"); w.Code != 403 {
		t.Errorf("de fora: %d", w.Code)
	}
	if w := post(a, a.base()+"ajuda", form, origem); w.Code != 303 || len(enviadas) != 1 || enviadas[0].Name != "internet" || enviadas[0].Detail != "sem rede <x>" || enviadas[0].Contact != "ramal 1" {
		t.Fatalf("%d %+v", w.Code, enviadas)
	}
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); !strings.Contains(pg, "Pedido nº 9 enviado.") || strings.Contains(pg, "sem rede") {
		t.Error("aceito: o aviso, e o formulário limpo")
	}
	resposta.Result = &protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: "Você já mandou este pedido."}
	post(a, a.base()+"ajuda", form, origem)
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); !strings.Contains(pg, "Você já mandou") || !strings.Contains(pg, "sem rede &lt;x&gt;</textarea>") || !strings.Contains(pg, `value="internet" selected`) {
		t.Error("o rascunho não voltou")
	}
	form.Set("texto", "oi")
	post(a, a.base()+"ajuda", form, origem)
	if len(enviadas) != 2 {
		t.Error("o texto curto nem sai")
	}
	resposta.Result = &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpCancelled, Message: "Encerrado."}
	if post(a, a.base()+"ajuda-encerrar", url.Values{"id": {"5"}}, origem); enviadas[2].Op != localapi.OpHelpClose || enviadas[2].ID != 5 {
		t.Errorf("%+v", enviadas)
	}
	resposta.Result = &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpRated, Message: "Obrigado!"}
	if post(a, a.base()+"ajuda-avaliar", url.Values{"id": {"4"}, "nota": {"ruim"}, "texto": {" demorou "}}, origem); enviadas[3].Op != localapi.OpHelpClose || enviadas[3].ID != 4 || enviadas[3].Name != "ruim" || enviadas[3].Detail != "demorou" {
		t.Errorf("%+v", enviadas[3])
	}
	if w := post(a, a.base()+"ajuda-encerrar", url.Values{"id": {"x"}}, origem); w.Code != 400 {
		t.Errorf("ID ruim: %d", w.Code)
	}
	for range protocol.MaxOpenHelp {
		loja.Catalog.Help.Tickets = append(loja.Catalog.Help.Tickets, protocol.SelfServiceHelpView{ID: 10, State: protocol.HelpNew})
	}
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); !strings.Contains(pg, "pedidos abertos demais") || strings.Contains(pg, `name="assunto"`) {
		t.Error("cheio: sem o formulário")
	}
}

// A conversa: as mensagens dos dois lados, escapadas; responder no aberto e "não resolveu" no
// encerrado há pouco; o que não foi aceito volta; servidor anterior não oferece.
func TestConversaNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	agora := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	loja.Catalog.Help = &protocol.SelfServiceHelpState{Tickets: []protocol.SelfServiceHelpView{
		{ID: 5, Category: "impressora", Text: "não imprime", State: protocol.HelpAttending, By: "bia", Reply: "Qual delas?", CreatedAt: agora, CanReply: true,
			Talk: []protocol.SelfServiceHelpLine{{At: agora, By: "bia", Text: "Qual delas?"}, {At: agora, Text: "A do <corredor>"}}},
		{ID: 4, Category: "lento", Text: "lento", State: protocol.HelpDone, Reply: "Troquei o disco", CreatedAt: agora, CanReply: true},
		{ID: 3, Category: "outro", Text: "velho", State: protocol.HelpDone, CreatedAt: agora}}}
	c := &canal{loja: loja}
	var enviadas []localapi.Request
	resposta := localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpAnswered, HelpID: 5, Message: "Mensagem enviada."}}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpHelpReply {
			enviadas = append(enviadas, r)
			return resposta, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	pg := get(a, a.base()+"?aba=ajuda").Body.String()
	for _, quer := range []string{"bia, da TI", "Você · ", "A do &lt;corredor&gt;", "Responder à TI", "Não resolveu? Conte o que falta", "Resposta da TI: Troquei o disco"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if strings.Count(pg, `action="ajuda-responder"`) != 2 || strings.Contains(pg, "Resposta da TI: Qual delas?") {
		t.Error("um formulário por pedido que aceita resposta, e a resposta uma vez só")
	}
	if strings.Contains(pg, `title="a TI respondeu"`) {
		t.Error("a última palavra é da pessoa: nada a ver")
	}
	origem := "http://127.0.0.1:5555"
	manda := func(id, texto string) int {
		return post(a, a.base()+"ajuda-responder", url.Values{"id": {id}, "texto": {texto}}, origem).Code
	}
	if manda("5", " é a\r\ncolorida ") != 303 || len(enviadas) != 1 || enviadas[0].ID != 5 || enviadas[0].Detail != "é a\ncolorida" {
		t.Fatalf("%+v", enviadas)
	}
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); !strings.Contains(pg, "Mensagem enviada.") {
		t.Error("o aviso")
	}
	if manda("5", "."); len(enviadas) != 1 {
		t.Error("curta demais nem sai")
	}
	resposta.Result = &protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: "O pedido acabou de mudar."}
	manda("4", "voltou <hoje>")
	pg = get(a, a.base()+"?aba=ajuda").Body.String()
	if !strings.Contains(pg, "acabou de mudar") || !strings.Contains(pg, `<details class="responder" open>`) || strings.Count(pg, "voltou &lt;hoje&gt;</textarea>") != 1 {
		t.Error("o texto volta no pedido certo")
	}
	if manda("x", "oi oi") != 400 || post(a, a.base()+"ajuda-responder", url.Values{"id": {"5"}, "texto": {"oi oi"}}, "http://exemplo.invalid").Code != 403 {
		t.Error("ID ruim e outra origem")
	}
}

// O balão: assumido, respondido, resolvido; o que a própria pessoa fez, não.
func TestAvisoDaAjuda(t *testing.T) {
	v := func(estado, resp, por string) protocol.SelfServiceHelpView {
		return protocol.SelfServiceHelpView{ID: 5, State: estado, Reply: resp, By: por}
	}
	novo := helpKey(v(protocol.HelpNew, "", ""))
	atendendo := helpKey(v(protocol.HelpAttending, "já vou", "bia"))
	for _, c := range []struct {
		agora protocol.SelfServiceHelpView
		antes string
		quer  string
	}{
		{v(protocol.HelpAttending, "", "bia"), novo, "Pedido de ajuda nº 5: bia, da TI, está atendendo"},
		{v(protocol.HelpAttending, "já\nvou", "bia"), novo, "Pedido de ajuda nº 5, resposta da TI: já vou"},
		{v(protocol.HelpDone, "troquei", "bia"), atendendo, "Pedido de ajuda nº 5 resolvido: troquei"},
		{v(protocol.HelpDone, "", "bia"), atendendo, "Pedido de ajuda nº 5 resolvido"},
		{v(protocol.HelpNew, "já vou", ""), atendendo, ""},
		{v(protocol.HelpCancelled, "já vou", ""), atendendo, ""},
	} {
		if got := helpNotice(c.agora, c.antes); got != c.quer {
			t.Errorf("%+v: %q", c.agora, got)
		}
	}
}

// O ícone avisa a mudança, e não o que já estava lá na primeira conferência.
func TestIconeAvisaAAjuda(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Items = nil
	est := &protocol.SelfServiceHelpState{Tickets: []protocol.SelfServiceHelpView{{ID: 5, State: protocol.HelpAttending, Reply: "antiga"}}}
	loja.Catalog.Help = est
	n := 0
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if n++; n == 2 {
			cat := *loja.Catalog
			cat.Help = &protocol.SelfServiceHelpState{Tickets: []protocol.SelfServiceHelpView{{ID: 5, State: protocol.HelpDone, Reply: "pronto"}}}
			return localapi.Response{OK: true, Catalog: &cat}, nil
		}
		return loja, nil
	})
	a.approvalEvery = 10 * time.Millisecond
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	out := make(chan Notice, 4)
	go a.Watch(ctx, time.Millisecond, time.Hour, out)
	select {
	case x := <-out:
		if len(x.Done) != 1 || x.Done[0] != "Pedido de ajuda nº 5 resolvido: pronto" || x.Tab() != tabHelp {
			t.Errorf("%+v", x)
		}
	case <-ctx.Done():
		t.Fatal("sem aviso")
	}
}

// "Tente resolver agora": só com o que a TI liberou; o clique espera o computador e volta com o
// resultado em palavras; a recusa e a demora também se explicam.
func TestTenteResolverNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	c := &canal{loja: loja}
	var pedidos []localapi.Request
	resposta := localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceFixAsked, JobID: 31}}
	consultas := 0
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpHelpFix {
			pedidos = append(pedidos, r)
			return resposta, nil
		}
		if f := loja.Catalog.Help.Fixing; r.Op == localapi.OpCatalog && f != nil && len(pedidos) > 0 {
			if consultas++; consultas == 3 {
				f.State, f.Text = protocol.SelfFixDone, "A impressão foi <destravada>."
			}
		}
		return c.call(ctx, r)
	})
	a.Addr, a.fixCheck = "127.0.0.1:5555", time.Millisecond
	loja.Catalog.Help = &protocol.SelfServiceHelpState{}
	aba := func() string { return get(a, a.base()+"?aba=ajuda").Body.String() }
	if strings.Contains(aba(), "Tente resolver agora") {
		t.Error("nada liberado: sem o quadro")
	}
	loja.Catalog.Help.Fixes = []protocol.SelfServiceFixOption{{ID: "impressao", Label: "A impressora não imprime", Hint: "Esvazia a fila & religa."}}
	loja.Catalog.Help.Fixing = &protocol.SelfServiceFixing{JobID: 31, Label: "A impressora não imprime", State: protocol.SelfFixRunning}
	pg := aba()
	for _, quer := range []string{"Tente resolver agora", "A impressora não imprime", "Esvazia a fila &amp; religa.", `value="impressao"`, "está cuidando disto", "Ver se terminou", `id="pedir"`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("aba sem %q", quer)
		}
	}
	origem, form := "http://127.0.0.1:5555", url.Values{"correcao": {"impressao"}}
	if w := post(a, a.base()+"ajuda-corrigir", form, "http://exemplo.invalid"); w.Code != 403 || len(pedidos) != 0 {
		t.Errorf("de fora: %d", w.Code)
	}
	if w := post(a, a.base()+"ajuda-corrigir", form, origem); w.Code != 303 || len(pedidos) != 1 || pedidos[0].Name != "impressao" || consultas != 3 {
		t.Fatalf("%d %+v, %d consultas", w.Code, pedidos, consultas)
	}
	if pg := aba(); !strings.Contains(pg, "A impressão foi &lt;destravada&gt;. Não resolveu?") || strings.Contains(pg, "Ver se terminou") {
		t.Error("o resultado")
	}
	resposta.Result = &protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: "Isso acabou de ser feito."}
	post(a, a.base()+"ajuda-corrigir", form, origem)
	if !strings.Contains(aba(), "Isso acabou de ser feito.") {
		t.Error("a recusa")
	}
	resposta = localapi.Response{Code: localapi.CodeLimit, Error: "devagar"}
	post(a, a.base()+"ajuda-corrigir", form, origem)
	if !strings.Contains(aba(), `class="aviso erro"`) {
		t.Error("o limite do canal")
	}
}

// As perguntas do assunto: só as do escolhido entram no pedido, e voltam se ele não foi aceito.
func TestPerguntasNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Help = &protocol.SelfServiceHelpState{}
	c := &canal{loja: loja}
	var enviadas []localapi.Request
	resposta := localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceHelpOpened, HelpID: 9, Message: "Enviado."}}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpHelp {
			enviadas = append(enviadas, r)
			return resposta, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	origem := "http://127.0.0.1:5555"
	pg := get(a, a.base()+"?aba=ajuda").Body.String()
	if !strings.Contains(pg, `<div class="perg perg-impressora"><label for="resp-impressora-0">Qual impressora, e onde ela fica?`) || strings.Contains(pg, "perg-outro") {
		t.Errorf("perguntas:\n%s", pg)
	}
	if css := get(a, a.base()+"estilo.css").Body.String(); !strings.Contains(css, ".perg{display:none}") || !strings.Contains(css, "form:has(option[value=impressora]:checked) .perg-impressora{display:block}") {
		t.Error("o CSS que mostra as do assunto")
	}
	form := url.Values{"assunto": {"impressora"}, "texto": {"não sai nada"}, "resp-impressora-0": {" a do <corredor> "}, "resp-programa-0": {"editor"}, "resp-impressora-9": {"x"}}
	post(a, a.base()+"ajuda", form, origem)
	if len(enviadas) != 1 || enviadas[0].Detail != "não sai nada\nImpressora: a do <corredor>" {
		t.Fatalf("%+v", enviadas)
	}
	resposta.Result = &protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: "Agora não."}
	post(a, a.base()+"ajuda", form, origem)
	pg = get(a, a.base()+"?aba=ajuda").Body.String()
	if !strings.Contains(pg, `name="resp-impressora-0" value="a do &lt;corredor&gt;"`) || !strings.Contains(pg, ">não sai nada</textarea>") || strings.Contains(pg, `value="editor"`) {
		t.Errorf("o rascunho:\n%s", pg)
	}
	// Só as respostas não bastam, e o total respeita o limite.
	n := len(enviadas)
	form.Set("texto", "")
	post(a, a.base()+"ajuda", form, origem)
	form.Set("texto", strings.Repeat("a", protocol.MaxHelpText))
	post(a, a.base()+"ajuda", form, origem)
	if pg := get(a, a.base()+"?aba=ajuda").Body.String(); len(enviadas) != n || !strings.Contains(pg, "Encurte um pouco") {
		t.Errorf("limites: %d", len(enviadas)-n)
	}
}
