package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Todo campo de formulário escrito nos modelos do painel tem nome para o leitor de tela:
// aria-label ou title, ou um id com <label for> igual no mesmo arquivo, ou um <label> aberto
// em volta. Lido do código, vale também para os formulários que só aparecem com dados
// (campanhas, perguntas, ofertas, Shield, vizinhos), que o teste das páginas não vê.
func TestCamposDosModelosTemRotulo(t *testing.T) {
	campo := regexp.MustCompile(`<(input|select|textarea)\b[^>]*>`)
	tipo := regexp.MustCompile(`\btype="([^"]*)"`)
	id := regexp.MustCompile(`\bid="([^"]*)"`)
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
		for _, loc := range campo.FindAllStringIndex(src, -1) {
			tag := src[loc[0]:loc[1]]
			if m := tipo.FindStringSubmatch(tag); m != nil {
				switch strings.ToLower(m[1]) {
				case "hidden", "submit", "button", "reset", "image":
					continue
				}
			}
			vistos++
			if strings.Contains(tag, "aria-label") || strings.Contains(tag, `title="`) {
				continue
			}
			if m := id.FindStringSubmatch(tag); m != nil && strings.Contains(src, `for="`+m[1]+`"`) {
				continue
			}
			antes := src[:loc[0]]
			if strings.LastIndex(antes, "<label") > strings.LastIndex(antes, "</label>") {
				continue // dentro de um <label>
			}
			linha := strings.Count(antes, "\n") + 1
			t.Errorf("%s:%d: campo sem rótulo: %s", f, linha, tag)
		}
	}
	if vistos < 100 {
		t.Fatalf("poucos campos achados (%d): a leitura dos modelos não está funcionando", vistos)
	}
	t.Logf("%d campos conferidos nos modelos", vistos)
}

// O erro da página já sai no alto dela (o modelo "topo"): a página que o escreve de novo mostra a mesma mensagem duas vezes.
func TestErroDaPaginaSaiUmaVez(t *testing.T) {
	modelo := regexp.MustCompile("(?s)pages\\.New\\(\"([^\"]+)\"\\)\\.Parse\\(`(.*?)`")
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
		for _, m := range modelo.FindAllStringSubmatch(string(b), -1) {
			if !strings.HasPrefix(m[2], `{{template "topo" .}}`) {
				continue
			}
			if vistos++; strings.Contains(m[2], `{{if .Error}}<p class="aviso erro"`) {
				t.Errorf("%s: a página %q escreve de novo o erro que o topo já mostra", f, m[1])
			}
		}
	}
	if vistos < 20 {
		t.Fatalf("poucas páginas achadas (%d): a leitura dos modelos não está funcionando", vistos)
	}
}
