package userapp

import (
	"context"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// canalSugestao: o canal falso com a sugestão de programa.
type canalSugestao struct {
	*canal
	smu      sync.Mutex
	resposta localapi.Response
	enviadas []localapi.Request
}

func (c *canalSugestao) call(ctx context.Context, r localapi.Request) (localapi.Response, error) {
	if r.Op == localapi.OpSuggest {
		c.smu.Lock()
		defer c.smu.Unlock()
		c.enviadas = append(c.enviadas, r)
		return c.resposta, nil
	}
	return c.canal.call(ctx, r)
}

// O formulário "Não achou o programa?" da Loja, a sugestão aceita (vai a Meus pedidos), a não
// aceita (o texto volta ao formulário) e as sugestões com a resposta da TI.
func TestSugestaoNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	agora := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
	loja.Catalog.Suggestions = []protocol.SelfServiceSuggestionView{
		{ID: 4, Name: "Editor de Diagramas", Detail: "Para os fluxos\ndo setor", State: protocol.SuggestionRefused,
			Note: "Já temos o <b>Visio</b> na loja.", CreatedAt: agora, AnsweredAt: &agora},
		{ID: 3, Name: "Leitor 3D", State: protocol.SuggestionNew, CreatedAt: agora},
	}
	c := &canalSugestao{canal: &canal{loja: loja}}
	a := New(c.call)
	a.Addr = "127.0.0.1:5555"
	a.Now = func() time.Time { return agora }

	pg := get(a, a.base()+"?aba=loja").Body.String()
	for _, quer := range []string{`id="sugerir"`, `action="` + a.base() + `sugerir"`, `name="nome"`, `maxlength="100"`, `name="detalhe"`, `maxlength="500"`, "Sugerir à TI"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("formulário sem %q", quer)
		}
	}
	// A busca que não achou nada já preenche o nome.
	if pg := get(a, a.base()+"?aba=loja&busca=Gerador+de+QR").Body.String(); !strings.Contains(pg, `name="nome" value="Gerador de QR"`) {
		t.Errorf("a busca sem resultado não preencheu o nome")
	}
	// Meus pedidos: as sugestões, com a resposta da TI escapada.
	pg = get(a, a.base()+"?aba=pedidos").Body.String()
	for _, quer := range []string{`id="sugestoes"`, "Editor de Diagramas", "sugestão nº 4", "Recusada pela TI", "Resposta da TI: Já temos o &lt;b&gt;Visio&lt;/b&gt; na loja.",
		"Você escreveu: Para os fluxos\ndo setor", "Enviada à TI"} {
		if !strings.Contains(pg, quer) {
			t.Errorf("Meus pedidos sem %q", quer)
		}
	}

	// Aceita: vai a Meus pedidos com a mensagem do servidor; o texto chega limpo ao canal.
	c.resposta = localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceSuggested, SuggestionID: 5, Message: "Sugestão enviada à equipe de TI: Gerador de QR."}}
	w := post(a, a.base()+"sugerir", url.Values{"nome": {"  Gerador  de QR "}, "detalhe": {"Para os cartazes\r\n"}}, "http://127.0.0.1:5555")
	if w.Code != 303 || !strings.HasSuffix(w.Header().Get("Location"), "?aba=pedidos#sugestoes") {
		t.Fatalf("aceita: %d %q", w.Code, w.Header().Get("Location"))
	}
	if len(c.enviadas) != 1 || c.enviadas[0].Name != "Gerador de QR" || c.enviadas[0].Detail != "Para os cartazes" {
		t.Fatalf("enviada: %+v", c.enviadas)
	}
	if pg := get(a, a.base()+"?aba=pedidos").Body.String(); !strings.Contains(pg, "Sugestão enviada à equipe de TI: Gerador de QR.") {
		t.Errorf("sem a mensagem de sucesso")
	}
	// Recusada (repetida): volta à Loja com o aviso e o texto preenchido, uma vez.
	c.resposta = localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceRefused, Message: "Você já sugeriu Leitor 3D."}}
	w = post(a, a.base()+"sugerir", url.Values{"nome": {"Leitor 3D"}, "detalhe": {"para os <modelos>"}}, "http://127.0.0.1:5555")
	if !strings.HasSuffix(w.Header().Get("Location"), "?aba=loja#sugerir") {
		t.Fatalf("recusada: %q", w.Header().Get("Location"))
	}
	pg = get(a, a.base()+"?aba=loja").Body.String()
	if !strings.Contains(pg, "Você já sugeriu Leitor 3D.") || !strings.Contains(pg, `value="Leitor 3D"`) || !strings.Contains(pg, "para os &lt;modelos&gt;</textarea>") {
		t.Errorf("o rascunho não voltou:\n%s", pg)
	}
	if pg := get(a, a.base()+"?aba=loja").Body.String(); strings.Contains(pg, `value="Leitor 3D"`) {
		t.Errorf("o rascunho ficou para sempre")
	}
	// Texto fora do formato: nem vai ao canal.
	antes := len(c.enviadas)
	for _, f := range []url.Values{{"nome": {"x"}}, {"nome": {""}}, {"nome": {strings.Repeat("é", 101)}}, {"nome": {"Editor"}, "detalhe": {strings.Repeat("é", 501)}}} {
		if w := post(a, a.base()+"sugerir", f, "http://127.0.0.1:5555"); !strings.HasSuffix(w.Header().Get("Location"), "#sugerir") {
			t.Errorf("%v: %q", f, w.Header().Get("Location"))
		}
	}
	if len(c.enviadas) != antes {
		t.Errorf("texto ruim foi ao canal")
	}
	pg = get(a, a.base()+"?aba=loja").Body.String()
	if !strings.Contains(pg, "500 letras") || !strings.Contains(pg, ">"+strings.Repeat("é", 500)+"</textarea>") {
		t.Errorf("o rascunho longo não voltou cortado")
	}
	// O canal recusando (servidor anterior, limite): a frase do agente.
	c.resposta = localapi.Response{Code: localapi.CodeServer, Error: "o servidor ainda não recebe sugestões de programa; avise o suporte"}
	post(a, a.base()+"sugerir", url.Values{"nome": {"Gerador de QR"}}, "http://127.0.0.1:5555")
	if pg := get(a, a.base()+"?aba=loja").Body.String(); !strings.Contains(pg, "O servidor ainda não recebe sugestões de programa; avise o suporte.") {
		t.Errorf("sem a frase do agente")
	}
	// De outra origem: recusado antes de tudo.
	antes = len(c.enviadas)
	if w := post(a, a.base()+"sugerir", url.Values{"nome": {"Gerador de QR"}}, "http://evil.example"); w.Code != 403 || len(c.enviadas) != antes {
		t.Errorf("outra origem: %d", w.Code)
	}
}

// A resposta da TI a uma sugestão vira aviso no ícone (só a mudança; a que já estava respondida
// na primeira conferência, não).
func TestAvisoDaRespostaASugestao(t *testing.T) {
	loja := lojaDeTeste(0)
	loja.Catalog.Items = nil
	loja.Catalog.Suggestions = []protocol.SelfServiceSuggestionView{
		{ID: 2, Name: "Leitor 3D", State: protocol.SuggestionNew},
		{ID: 1, Name: "Antigo", State: protocol.SuggestionRefused, Note: "não"},
	}
	c := &canal{loja: loja}
	a := appDeTeste(c)
	a.approvalEvery = 10 * time.Millisecond
	out := make(chan Notice, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go a.Watch(ctx, time.Millisecond, time.Hour, out)
	time.Sleep(30 * time.Millisecond)
	select {
	case n := <-out:
		t.Fatalf("aviso sem mudança: %+v", n)
	default:
	}
	c.mu.Lock()
	c.loja.Catalog.Suggestions = []protocol.SelfServiceSuggestionView{
		{ID: 2, Name: "Leitor 3D", State: protocol.SuggestionAdded, Note: "Já está na Loja."},
		{ID: 1, Name: "Antigo", State: protocol.SuggestionRefused, Note: "não"},
	}
	c.mu.Unlock()
	select {
	case n := <-out:
		title, text := noticeText(n)
		if title != "Resposta da TI" || text != "Sugestão de Leitor 3D: aceita pela TI (Já está na Loja.)." || n.Tab() != tabRequests {
			t.Errorf("aviso: %q %q %q", title, text, n.Tab())
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a resposta da TI não virou aviso")
	}
}

// O balão do Windows guarda 255 unidades UTF-16 do texto (63 do título) e corta o resto sem
// aviso, às vezes no meio de um emoji. Com o nome da sugestão (até 100) e a resposta da TI (até
// 400), o fim da resposta sumia no meio da palavra. Agora o texto chega cortado com "…", sem
// partir caractere, e a resposta numa linha só (inteira, ela está na Central).
func TestBalaoDaRespostaCabeNoWindows(t *testing.T) {
	nota := strings.Repeat("Já temos um editor parecido na loja.\n", 10) + "😀😀😀"
	sg := protocol.SelfServiceSuggestionView{ID: 1, Name: strings.Repeat("Programa ", 11), State: protocol.SuggestionRefused, Note: nota}
	title, text := noticeText(Notice{Done: []string{suggestionNotice(sg)}})
	if n := len(utf16.Encode([]rune(text))); n > balloonText {
		t.Errorf("texto com %d unidades UTF-16 (máximo %d)", n, balloonText)
	}
	if !strings.HasSuffix(text, "…") || !utf8.ValidString(text) || strings.Contains(text, "\n") {
		t.Errorf("texto: %q", text)
	}
	if n := len(utf16.Encode([]rune(title))); n > balloonTitle {
		t.Errorf("título com %d unidades", n)
	}
	// Curto, fica inteiro.
	sg.Note = "Já temos outro editor."
	if _, text := noticeText(Notice{Done: []string{suggestionNotice(sg)}}); !strings.HasSuffix(text, "(Já temos outro editor.).") {
		t.Errorf("curto: %q", text)
	}
	// Emoji (duas unidades UTF-16) bem no limite não é partido.
	s := clipBalloon(strings.Repeat("a", balloonText-2)+"😀😀", balloonText)
	if !utf8.ValidString(s) || len(utf16.Encode([]rune(s))) > balloonText || !strings.HasSuffix(s, "a…") {
		t.Errorf("emoji no limite: %q", s[len(s)-8:])
	}
}
