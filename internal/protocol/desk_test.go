package protocol

import (
	"net/url"
	"strings"
	"testing"
)

// O resumo cabe no que os servidores aceitam, e o que sai é o fim, por linhas inteiras.
func TestResumoCabeNoEndereco(t *testing.T) {
	const at = "https://chamados.exemplo.local/novo?a=1&d={resumo}"
	le := func(texto string) string {
		t.Helper()
		u, err := url.Parse(DeskFill(at, texto))
		if err != nil || len(u.RawQuery) > 2000 || u.Query().Get("a") != "1" {
			t.Fatalf("%v %d", err, len(u.RawQuery))
		}
		return u.Query().Get("d")
	}
	if g := le("Não abre: ç & <x>\nlinha 2\n"); g != "Não abre: ç & <x>\nlinha 2" {
		t.Errorf("%q", g)
	}
	longo := "primeira\n" + strings.Repeat("uma linha com acentuação e símbolos: çãõé & 100%\n", 60)
	if g := le(longo); !strings.HasPrefix(g, "primeira\numa linha") || !strings.HasSuffix(g, "100%") || len(g) < 500 {
		t.Errorf("cortado: %q", g)
	}
	if g := le(strings.Repeat("ç", 5000)); g == "" || strings.Trim(g, "ç") != "" {
		t.Errorf("uma linha só: %q", g)
	}
	if g := le(""); g != "" {
		t.Errorf("vazio: %q", g)
	}
}
