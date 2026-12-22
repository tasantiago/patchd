package api_test

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/oidc"
	"github.com/tasantiago/patchd/internal/oidc/oidctest"
)

func cookieVolta(w *httptest.ResponseRecorder) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == "patchd_volta" {
			return c
		}
	}
	return nil
}

func TestVoltaAoLugarDepoisDeEntrar(t *testing.T) {
	h, _, _ := ambientePainel(t)
	const destino = "/painel/atendimento/42?aba=conversa&q=imp%C3%A7+x"
	w := pagina(h, "GET", destino, "", nil)
	c := cookieVolta(w)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/painel/entrar" || c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.MaxAge != 900 {
		t.Fatalf("sem sessão: %d %+v", w.Code, c)
	}
	par := "patchd_volta=" + c.Value
	// Senha errada não esquece o lugar.
	if w := entra(h, "thyago", "errada", "198.51.100.7", "Cookie", par); w.Code != http.StatusUnauthorized || cookieVolta(w) != nil {
		t.Errorf("senha errada: %d", w.Code)
	}
	w = entra(h, "thyago", senhaAdmin, "198.51.100.7", "Cookie", par)
	if w.Header().Get("Location") != destino {
		t.Errorf("entrou e foi para %q", w.Header().Get("Location"))
	}
	if c := cookieVolta(w); c == nil || c.MaxAge >= 0 {
		t.Error("o lugar tem de ser esquecido depois de usado")
	}
	if w := entra(h, "thyago", senhaAdmin, "198.51.100.7"); w.Header().Get("Location") != "/painel/" || cookieVolta(w) != nil {
		t.Errorf("sem lugar: %q", w.Header().Get("Location"))
	}
	// Quem não é página não é lembrado: a inicial, arquivos e imagens.
	for _, u := range []string{"/painel/", "/painel/maquinas/x/pendencias.csv"} {
		if c := cookieVolta(pagina(h, "GET", u, "", nil)); c != nil {
			t.Errorf("%s lembrado: %+v", u, c)
		}
	}
	if c := cookieVolta(pagina(h, "GET", destino, "", nil, "Sec-Fetch-Dest", "image")); c != nil {
		t.Error("imagem lembrada")
	}
}

// O cookie vem do navegador: nada que não seja uma página do painel é aceito.
func TestVoltaSoParaOPainel(t *testing.T) {
	h, _, _ := ambientePainel(t)
	for _, u := range []string{"https://malicioso.exemplo.local/painel/x", "//malicioso.exemplo.local/painel/x", "/painel/../..//malicioso.exemplo.local", "/painel//x", `/painel/\malicioso`,
		"/painel/x\r\nSet-Cookie: a=b", "javascript:alert(1)", "/painel/sair", "/painel/entrar", "/painel/oidc/retorno?code=1", "/api/v1/x", "/painel/%2e%2e/x", "/painel", "",
		"/painel/x?q=" + strings.Repeat("a", 1600), "/painel/estilo.css"} {
		w := entra(h, "thyago", senhaAdmin, "198.51.100.8", "Cookie", "patchd_volta="+base64.RawURLEncoding.EncodeToString([]byte(u)))
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/painel/" {
			t.Errorf("%q aceito: %d %q", u, w.Code, w.Header().Get("Location"))
		}
	}
	if w := entra(h, "thyago", senhaAdmin, "198.51.100.8", "Cookie", "patchd_volta=%%%"); w.Header().Get("Location") != "/painel/" {
		t.Error("cookie quebrado")
	}
}

// A sessão venceu com a resposta escrita: o texto volta para copiar, e a senha nunca.
func TestTextoNaoEnviadoVolta(t *testing.T) {
	h, _, _ := ambientePainel(t)
	form := url.Values{"texto": {"Troquei o <cabo> da impressora"}, "senha": {"segredo-do-formulario"}}
	w := pagina(h, "POST", "/painel/atendimento/42/acao", "", form, "Referer", "http://example.com/painel/atendimento/42")
	b := w.Body.String()
	if w.Code != http.StatusUnauthorized || !strings.Contains(b, "Troquei o &lt;cabo&gt; da impressora</textarea>") || strings.Contains(b, "segredo-do-formulario") {
		t.Fatalf("%d\n%s", w.Code, b)
	}
	c := cookieVolta(w)
	if c == nil {
		t.Fatal("sem o lugar")
	}
	if w := entra(h, "thyago", senhaAdmin, "198.51.100.9", "Cookie", "patchd_volta="+c.Value); w.Header().Get("Location") != "/painel/atendimento/42" {
		t.Errorf("volta para o pedido: %q", w.Header().Get("Location"))
	}
	// Sem texto, o de sempre; e a página de outro site não vira destino.
	w = pagina(h, "POST", "/painel/atendimento/42/acao", "", url.Values{"x": {"1"}}, "Referer", "http://malicioso.exemplo.local/painel/atendimento/9")
	if w.Code != http.StatusSeeOther || cookieVolta(w) != nil {
		t.Errorf("%d %+v", w.Code, cookieVolta(w))
	}
}

// O link aberto do Telegram Web chega sem o cookie da sessão (SameSite=Strict): a página de entrar
// oferece o próprio link, e só nesse caso.
func TestLinkDeOutroSiteOfereceAPagina(t *testing.T) {
	h, _, _ := ambientePainel(t)
	par := "patchd_volta=" + base64.RawURLEncoding.EncodeToString([]byte("/painel/atendimento/42"))
	const link = `<a href="/painel/atendimento/42">`
	if b := pagina(h, "GET", "/painel/entrar", "", nil, "Cookie", par, "Sec-Fetch-Site", "cross-site").Body.String(); !strings.Contains(b, link) {
		t.Errorf("de outro site:\n%s", b)
	}
	if b := pagina(h, "GET", "/painel/entrar", "", nil, "Cookie", par, "Sec-Fetch-Site", "same-origin").Body.String(); strings.Contains(b, link) {
		t.Error("de dentro do painel, a sessão venceu mesmo")
	}
}

func TestVoltaPeloRHBK(t *testing.T) {
	p := oidctest.New(t)
	prov, err := oidc.New(oidc.Config{Issuer: p.Issuer(), ClientID: oidctest.ClientID, ClientSecret: oidctest.ClientSecret,
		RedirectURL: "https://127.0.0.1:18443/painel/oidc/retorno", RolesClaim: "groups", AdminRole: "patchd-admin", ReadRole: "patchd-leitura"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	h, _, _ := ambientePaginas(t, api.WithOIDC(prov))
	w := pagina(h, "GET", "/painel/oidc/entrar", "", nil)
	auth := w.Header().Get("Location")
	u, _ := url.Parse(auth)
	state := u.Query().Get("state")
	p.Authorize(auth, "Fulano.Lab", "patchd-admin")
	w = pagina(h, "GET", "/painel/oidc/retorno?code="+oidctest.Code+"&state="+url.QueryEscape(state), "", nil,
		"Cookie", "patchd_oidc="+state+"; patchd_volta="+base64.RawURLEncoding.EncodeToString([]byte("/painel/atendimento/42?aba=conversa&x=%27")))
	if b := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(b, `content="0;url=/painel/atendimento/42?aba=conversa&amp;x=%27"`) {
		t.Errorf("%d\n%s", w.Code, b)
	}
}
