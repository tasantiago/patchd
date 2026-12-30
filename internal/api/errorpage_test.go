package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// O erro curto do painel chega como página, com o motivo e a volta; fora do navegador, o texto de antes.
func TestPaginaDeErroDoPainel(t *testing.T) {
	h, _, _ := ambientePaginas(t)
	const nav = "text/html,application/xhtml+xml,*/*;q=0.8"
	for _, c := range []struct {
		method, path, cookie, accept string
		code                         int
		want, not                    []string
	}{
		{"GET", "/painel/nao-existe", sessaoAdmin, nav, 404, []string{"Não encontrei esta página", `action="/painel/buscar"`, `id="menu-principal"`, `lang="pt-BR"`}, []string{"404 page not found"}},
		{"GET", "/painel/jobs/999999/cancelar", sessaoAdmin, nav, 405, []string{"Este endereço é de um botão", "nada foi feito"}, []string{"Method Not Allowed", "o formulário continua"}},
		{"GET", "/painel/nao-existe", "", nav, 404, []string{"Não encontrei esta página", "Voltar ao início"}, []string{`id="menu-principal"`}},
		{"GET", "/painel/nao-existe", sessaoAdmin, "*/*", 404, []string{"404 page not found"}, []string{"<html"}},
		{"GET", "/api/v1/nao-existe", sessaoAdmin, nav, 404, nil, []string{"Não encontrei esta página"}},
		{"POST", "/painel/maquinas/nao%20vale/aposentar", sessaoAdmin, nav, 404, []string{"Não encontrei esta página"}, []string{"o formulário continua"}},
		{"GET", "/painel/apple.csv", sessaoAdmin, nav, 404, []string{"Integração indisponível."}, nil},
	} {
		w := pagina(h, c.method, c.path, c.cookie, url.Values{}, "Accept", c.accept)
		b := w.Body.String()
		if w.Code != c.code {
			t.Errorf("%s %s: %d, quer %d", c.method, c.path, w.Code, c.code)
		}
		for _, x := range c.want {
			if !strings.Contains(b, x) {
				t.Errorf("%s %s (%s): sem %q", c.method, c.path, c.accept, x)
			}
		}
		for _, x := range c.not {
			if strings.Contains(b, x) {
				t.Errorf("%s %s (%s): traz %q", c.method, c.path, c.accept, x)
			}
		}
		if strings.Contains(b, "<html") && (w.Header().Get("Content-Security-Policy") == "" || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html")) {
			t.Errorf("%s %s: página sem as defesas: %v", c.method, c.path, w.Header())
		}
	}
	// O recado do formulário recusado aparece, com a volta.
	w := pagina(h, "POST", "/painel/padronizacao", sessaoAdmin, url.Values{"nome": {strings.Repeat("x", 2<<20)}}, "Accept", nav)
	if b := w.Body.String(); w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(b, "Nada foi gravado.") || !strings.Contains(b, "o formulário continua preenchido") {
		t.Errorf("formulário grande demais: %d", w.Code)
	}
}
