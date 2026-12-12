package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Toda tabela escrita nos modelos do painel fica dentro de <div class="tabela">, a caixa que
// rola de lado no celular: fora dela, uma tabela larga faz a página inteira rolar. Lido do
// código: a tabela tem de vir logo depois da abertura da caixa (no mesmo trecho do modelo).
func TestTabelasDentroDaCaixaQueRola(t *testing.T) {
	tabela := regexp.MustCompile(`<table\b`)
	files, _ := filepath.Glob("*.go")
	vistas := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) // #nosec G304 -- os arquivos do próprio pacote
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, loc := range tabela.FindAllStringIndex(src, -1) {
			vistas++
			antes := src[max(0, loc[0]-400):loc[0]]
			// A location-table (Prédios e andares) é uma caixa que rola própria, com borda.
			abre := max(strings.LastIndex(antes, `class="tabela`), strings.LastIndex(antes, `class="location-table`))
			fecha := strings.LastIndex(antes, `</table>`)
			if abre >= 0 && abre > fecha {
				continue
			}
			linha := strings.Count(src[:loc[0]], "\n") + 1
			t.Errorf("%s:%d: tabela fora de <div class=\"tabela\">", f, linha)
		}
	}
	if vistas < 50 {
		t.Fatalf("poucas tabelas achadas (%d): a leitura dos modelos não está funcionando", vistas)
	}
	t.Logf("%d tabelas conferidas", vistas)
}
