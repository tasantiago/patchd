package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Todo <form method="post"> escrito nos modelos do painel aponta para uma rota POST que existe
// (um formulário para uma rota que não existe, ou que só aceita GET, daria 404/405 no clique).
// Lido do código, sem depender dos dados: vale também para os formulários que só aparecem com
// campanha, pergunta, oferta ou Shield ligado. Um action montado inteiro de variável é pulado.
func TestFormulariosApontamParaRotasPost(t *testing.T) {
	var posts []*regexp.Regexp
	for _, r := range lerRotas(t) {
		if r.Metodo == "POST" {
			p := regexp.QuoteMeta(strings.ReplaceAll(r.Caminho, "{$}", ""))
			p = regexp.MustCompile(`\\\{[a-z0-9]+\\\}`).ReplaceAllString(p, `[^/]+`)
			posts = append(posts, regexp.MustCompile("^"+p+"$"))
		}
	}
	form := regexp.MustCompile(`<form\b[^>]*>`)
	acao := regexp.MustCompile(`\baction="([^"]*)"`)
	modelo := regexp.MustCompile(`\{\{[^}]*\}\}`)
	files, _ := filepath.Glob("*.go")
	vistos := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) // #nosec G304 -- os arquivos do próprio pacote
		if err != nil {
			t.Fatal(err)
		}
		for _, tag := range form.FindAllString(string(src), -1) {
			if !strings.Contains(strings.ToLower(tag), `method="post"`) {
				continue
			}
			m := acao.FindStringSubmatch(tag)
			if m == nil || strings.HasPrefix(m[1], "{{") {
				continue // sem action (a própria página) ou montado inteiro de variável
			}
			a := modelo.ReplaceAllString(m[1], "x")
			if i := strings.IndexAny(a, "?#"); i >= 0 {
				a = a[:i]
			}
			vistos++
			if !slices.ContainsFunc(posts, func(re *regexp.Regexp) bool { return re.MatchString(a) }) {
				t.Errorf("%s: formulário POST para %q, que não é rota POST", f, m[1])
			}
		}
	}
	if vistos < 100 {
		t.Fatalf("poucos formulários achados (%d): a leitura dos modelos não está funcionando", vistos)
	}
	t.Logf("%d formulários POST conferidos nos modelos", vistos)
}
