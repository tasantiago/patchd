package userapp

import (
	"context"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

func TestGuiasNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	c := &canal{loja: loja}
	var votos []localapi.Request
	guias := localapi.Response{OK: true, Guides: []protocol.SelfServiceGuide{
		{ID: 1, Title: "Instalar a impressora do corredor", Text: "1. Abra <b>Impressoras</b>.\n2. Veja https://ajuda.exemplo.local/a?b=1&c=2.", Category: "impressora"},
		{ID: 2, Title: "Trocar a senha", Text: "Aperte Ctrl+Alt+Del.", Category: "acesso", Voted: "sim"}}}
	a := New(func(ctx context.Context, r localapi.Request) (localapi.Response, error) {
		switch r.Op {
		case localapi.OpGuides:
			return guias, nil
		case localapi.OpGuideVote:
			votos = append(votos, r)
			return localapi.Response{OK: true, Result: &protocol.SelfServiceResponse{Status: protocol.SelfServiceGuideVoted, Message: "Que bom!"}}, nil
		}
		return c.call(ctx, r)
	})
	a.Addr = "127.0.0.1:5555"
	ver := func(q string) string { return get(a, a.base()+"?aba="+q).Body.String() }
	if pg := ver("guias"); strings.Contains(pg, "Como fazer") {
		t.Error("sem guias no servidor, sem aba")
	}
	loja.Catalog.Guides = 2
	pg := ver("guias")
	for _, quer := range []string{"Abra &lt;b&gt;Impressoras&lt;/b&gt;.", `<a href="https://ajuda.exemplo.local/a?b=1&amp;c=2" target="_blank" rel="noopener noreferrer">https://ajuda.exemplo.local/a?b=1&amp;c=2</a>.`, "Você disse que este guia ajudou.", `value="nao">Não</button>`} {
		if !strings.Contains(pg, quer) {
			t.Errorf("sem %q", quer)
		}
	}
	if pg := ver("guias&busca=SENHA"); strings.Contains(pg, "corredor") || !strings.Contains(pg, "<details open>") {
		t.Error("busca: só o que combina, já aberto")
	}
	if pg := ver("guias&busca=xyz"); !strings.Contains(pg, "Nada com “xyz”") {
		t.Error("nada achado")
	}
	if pg := ver("guias&guia=2"); strings.Index(pg, "Trocar a senha") > strings.Index(pg, "Instalar a impressora") || strings.Count(pg, "<details open>") != 1 {
		t.Error("o guia pedido vem na frente, aberto")
	}

	// Na ajuda: o pedido que ninguém pegou mostra o guia que combina; o já atendido, não.
	loja.Catalog.Help = &protocol.SelfServiceHelpState{Tickets: []protocol.SelfServiceHelpView{
		{ID: 5, Category: "impressora", Text: "a impressora do corredor não imprime", State: protocol.HelpNew},
		{ID: 6, Category: "impressora", Text: "a impressora do corredor não imprime", State: protocol.HelpAttending}}}
	if pg := ver("ajuda"); strings.Count(pg, "talvez ajude") != 1 || !strings.Contains(pg, "guia=1") || !strings.Contains(pg, "Antes, vale olhar") {
		t.Error("o guia no pedido")
	}
	origem := "http://127.0.0.1:5555"
	manda := func(id, voto, de string) string {
		w := post(a, a.base()+"guia-ajudou", url.Values{"id": {id}, "ajudou": {voto}, "pedir": {"1"}}, de)
		if w.Code != 303 {
			return w.Result().Status
		}
		return w.Header().Get("Location")
	}
	if l := manda("1", "nao", origem); !strings.Contains(l, "aba=ajuda#pedir") || votos[0].ID != 1 || votos[0].Action != "nao" {
		t.Errorf("não ajudou: direto para o pedido: %s %+v", l, votos)
	}
	if l := manda("1", "sim", origem); !strings.Contains(l, "aba=guias&guia=1") {
		t.Errorf("ajudou: %s", l)
	}
	if l := manda("1", "sim", "http://exemplo.invalid"); !strings.HasPrefix(l, "403") {
		t.Error(l)
	}
	if l := manda("x", "sim", origem); !strings.HasPrefix(l, "400") {
		t.Error(l)
	}
	guias = localapi.Response{Code: localapi.CodeUnavailable}
	if pg := ver("guias"); !strings.Contains(pg, "Não foi possível ler os guias") {
		t.Error("servidor fora")
	}
}

// O link não deixa passar nada além de um endereço https.
func TestLinkify(t *testing.T) {
	for s, quer := range map[string]string{
		"sem link <i>":           "sem link &lt;i&gt;",
		"http://a.exemplo.local": "http://a.exemplo.local",
		"javascript:alert(1)":    "javascript:alert(1)",
		`https://a.b/"onclick=x`: `<a href="https://a.b/" target="_blank" rel="noopener noreferrer">https://a.b/</a>&#34;onclick=x`,
		"https://u:p@a.b/":       "https://u:p@a.b/",
		"(https://a.b/c).":       `(<a href="https://a.b/c" target="_blank" rel="noopener noreferrer">https://a.b/c</a>).`,
		"https://":               "https://",
	} {
		if g := string(linkify(s)); g != quer {
			t.Errorf("%q: %q", s, g)
		}
	}
}
