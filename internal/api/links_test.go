package api_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Todo link interno escrito nos modelos do painel (href="/painel/...") aponta para uma rota GET
// que existe: um link quebrado daria 404 no clique. Lido do código (os {{...}} viram um valor
// qualquer), vale também para os links que só aparecem com dados.
func TestLinksDoPainelApontamParaRotasGet(t *testing.T) {
	var gets []*regexp.Regexp
	for _, r := range lerRotas(t) {
		if r.Metodo == "GET" {
			p := regexp.QuoteMeta(r.Caminho)
			p = strings.ReplaceAll(p, `\{\$\}`, "")
			p = regexp.MustCompile(`\\\{[a-z0-9]+\\\}`).ReplaceAllString(p, `[^/]+`)
			if strings.HasSuffix(r.Caminho, "/") && !strings.HasSuffix(r.Caminho, "{$}") {
				p += ".*" // "GET /x/" pega tudo abaixo dele
			}
			gets = append(gets, regexp.MustCompile("^"+p+"$"))
		}
	}
	casa := func(a string) bool {
		return slices.ContainsFunc(gets, func(re *regexp.Regexp) bool { return re.MatchString(a) })
	}
	if casa("/painel/nao-existe") || !casa("/painel/maquinas/60ef97e4-0001") || !casa("/painel/inventario") {
		t.Fatal("o casamento dos links com as rotas GET não confere")
	}
	href := regexp.MustCompile(`\bhref="(/painel/[^"]*)"`)
	modelo := regexp.MustCompile(`\{\{[^}]*\}\}`)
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
		for _, m := range href.FindAllStringSubmatch(string(b), -1) {
			a := modelo.ReplaceAllString(m[1], "x")
			if i := strings.IndexAny(a, "?#"); i >= 0 {
				a = a[:i]
			}
			if strings.Contains(m[1], "{{if") || (strings.Contains(m[1], "{{") && strings.HasSuffix(a, "x") && strings.Count(a, "/") == 2) {
				continue // caminho com {{if}} (cada ramo é outro caminho) ou inteiro de variável (/painel/{{.Algo}})
			}
			vistos++
			if !slices.ContainsFunc(gets, func(re *regexp.Regexp) bool { return re.MatchString(a) }) {
				t.Errorf("%s: link para %q, que não é rota GET do painel", f, m[1])
			}
		}
	}
	if vistos < 100 {
		t.Fatalf("poucos links achados (%d): a leitura dos modelos não está funcionando", vistos)
	}
	t.Logf("%d links internos conferidos nos modelos", vistos)
}
