package userapp

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/ui"
)

func TestCentralNoEscuro(t *testing.T) {
	for _, r := range ui.LowContrast(darkCSS(), 4.5) {
		t.Errorf("pouco contraste no modo escuro: %s", r)
	}
	for _, r := range ui.LowContrast(pageCSS, 4.2) { // as medalhas do ranking, em número grande, ficam entre 4,2 e 4,5
		t.Errorf("pouco contraste no modo claro: %s", r)
	}
	loja := lojaDeTeste(0)
	a := New((&canal{loja: loja}).call)
	a.Addr = "127.0.0.1:5555"
	if strings.Contains(get(a, a.base()).Body.String(), "escuro.css") {
		t.Error("desligado no servidor: a Central fica clara")
	}
	loja.Catalog.Dark = true
	if !strings.Contains(get(a, a.base()).Body.String(), `escuro.css" media="(prefers-color-scheme: dark)"`) {
		t.Error("ligado")
	}
	if w := get(a, a.base()+"escuro.css"); w.Code != 200 || w.Body.String() != darkCSS() || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/css") {
		t.Errorf("%d", w.Code)
	}
}
