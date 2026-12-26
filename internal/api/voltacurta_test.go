package api_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/jobs"
)

// O que foi digitado volta no endereço da página. Com 70 mil letras, o cabeçalho passaria do que o navegador aceita. Achado na varredura.
func TestVoltaDoFormularioCabeNoCabecalho(t *testing.T) {
	_, priv, _ := jobs.GenerateKey()
	h, _, _ := ambientePaginas(t, api.WithJobKey(priv))
	muito := strings.Repeat("a", 70_000)
	for caminho, campos := range map[string][]string{"/painel/perguntas": {"sensor", "arg", "nome"}, "/painel/inventario/duplicado/remover": {"so", "nome", "fab", "arq"}} {
		for _, c := range campos {
			f := url.Values{"sensor": {"processo"}, "arg": {"x.exe"}, "so": {"windows"}}
			f.Set(c, muito)
			r := pagina(h, "POST", caminho, sessaoAdmin, f)
			if l := local(r); r.Code != http.StatusSeeOther || len(l) > 16<<10 || !strings.HasPrefix(l, "/painel/") {
				t.Errorf("%s, %s: %d, e um endereço de %d bytes", caminho, c, r.Code, len(l))
			}
		}
	}
}
