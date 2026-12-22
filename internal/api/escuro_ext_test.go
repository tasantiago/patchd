package api_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/protocol"
)

// O parâmetro vale na hora, no painel e na Central; desligado, a folha vai vazia.
func TestModoEscuroLigaEDesliga(t *testing.T) {
	par := parametrosFixos{}
	h, st, _ := ambientePaginas(t, append(comLoja(t), api.WithSettings(par))...)
	cred := credencialDe(t, st, maqWin)
	naCentral := func() bool {
		b, _ := json.Marshal(protocol.SelfServiceUser{Account: contaAna})
		var c protocol.SelfServiceCatalog
		_ = json.Unmarshal(envia(h, "POST", protocol.SelfServiceCatalogPath, cred, b).Body.Bytes(), &c)
		return c.Dark
	}
	folha := func() (string, string) {
		r := pagina(h, "GET", "/painel/escuro.css", "", nil)
		if r.Code != http.StatusOK || r.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("%d %v", r.Code, r.Header())
		}
		return r.Body.String(), r.Header().Get("ETag")
	}
	css, tag := folha()
	if css != "" || naCentral() {
		t.Error("nasce desligado")
	}
	par[api.DarkKey] = "1"
	css2, tag2 := folha()
	if !strings.HasPrefix(css2, ":root{color-scheme:dark}") || tag2 == tag || !naCentral() {
		t.Error("ligado")
	}
	if pg := pagina(h, "GET", "/painel/entrar", "", nil).Body.String(); !strings.Contains(pg, `href="/painel/escuro.css" media="screen and (prefers-color-scheme: dark)"`) {
		t.Error("a tela de login também")
	}
}
