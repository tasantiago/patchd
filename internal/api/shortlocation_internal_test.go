package api

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestEnderecoDeVoltaCurto(t *testing.T) {
	muito := strings.Repeat("ção ", 20_000)
	muitos := url.Values{}
	for i := range 200 {
		muitos.Add("item", strings.Repeat("x", 200)+string(rune('a'+i%26)))
	}
	for nome, c := range map[string]struct{ in, want string }{
		"o que cabe não muda":        {"/painel/x?a=%20b&c=1#d", "/painel/x?a=%20b&c=1#d"},
		"outro servidor, que cabe":   {"https://sso.exemplo.local/auth?state=1", "https://sso.exemplo.local/auth?state=1"},
		"um texto enorme":            {"/painel/x?" + url.Values{"erro": {"y"}, "motivo": {muito}}.Encode() + "#aqui", "erro=y"},
		"textos demais":              {"/painel/x?" + muitos.Encode(), "/painel/x"},
		"o próprio caminho é enorme": {"/painel/" + strings.Repeat("x", 9000), "/painel/"},
	} {
		rec := httptest.NewRecorder()
		s := &statusRecorder{ResponseWriter: rec}
		s.Header().Set("Location", c.in)
		s.WriteHeader(http.StatusSeeOther)
		l := rec.Header().Get("Location")
		if len(l) > maxLocation || !strings.Contains(l, c.want) || len(c.in) <= maxLocation && l != c.in {
			t.Errorf("%s: %d bytes, %.80q", nome, len(l), l)
		}
		if u, err := url.Parse(l); err != nil || strings.HasPrefix(c.in, "/painel/x?") && u.Path != "/painel/x" {
			t.Errorf("%s: %v %.80q", nome, err, l)
		}
	}
}
