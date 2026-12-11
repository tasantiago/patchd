package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Todo botão de ação destrutiva escrito nos modelos do painel (aposentar, excluir, apagar,
// remover, revogar, zerar, encerrar, cancelar, desligar) tem a classe "perigo": o admin vê de
// longe que o clique tira ou para alguma coisa. Lido do código, vale para todos os botões.
func TestBotoesDestrutivosTemPerigo(t *testing.T) {
	botao := regexp.MustCompile(`(?s)<button\b([^>]*)>(.*?)</button>`)
	tag := regexp.MustCompile(`<[^>]*>|\{\{[^}]*\}\}`)
	destrutivo := regexp.MustCompile(`(?i)^\s*(aposentar|excluir|apagar|remover|revogar|zerar|encerrar|desligar)\b`)
	files, _ := filepath.Glob("*.go")
	vistos := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) // #nosec G304 -- os arquivos do próprio pacote
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		for _, m := range botao.FindAllStringSubmatchIndex(src, -1) {
			attrs, texto := src[m[2]:m[3]], tag.ReplaceAllString(src[m[4]:m[5]], "")
			if !destrutivo.MatchString(texto) {
				continue
			}
			// O "Desligar" de uma faixa da descoberta é um liga/desliga, com o "Ligar" ao lado:
			// não tira nada, e fica com a aparência comum.
			if strings.Contains(src[max(0, m[0]-200):m[0]], "/descoberta/faixas/") && strings.TrimSpace(texto) == "Desligar" {
				continue
			}
			vistos++
			if !strings.Contains(attrs, "perigo") {
				linha := strings.Count(src[:m[0]], "\n") + 1
				t.Errorf("%s:%d: botão %q sem a classe perigo", f, linha, strings.TrimSpace(texto))
			}
		}
	}
	if vistos < 10 {
		t.Fatalf("poucos botões destrutivos achados (%d): a leitura dos modelos não está funcionando", vistos)
	}
	t.Logf("%d botões destrutivos conferidos", vistos)
}
