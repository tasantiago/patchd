package store

import (
	"go/ast"
	"go/parser"
	"go/printer"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Toda consulta ao banco é um texto fixo, ou uma das montadas abaixo, em que cada pedaço vem de uma
// lista fechada do próprio código. O valor de fora vai sempre como parâmetro ($1). Uma consulta nova
// montada com variável quebra este teste: leve o valor para um parâmetro ou, se for nome de tabela ou
// ordem, tire-o de uma lista fixa e acrescente a linha aqui (docs/seguranca-owasp.md).
func TestConsultasSemTextoDeFora(t *testing.T) {
	montadas := map[string]string{
		"applebusiness.go":          "query", // lista fixa de limpezas
		"biospw.go":                 "q",     // dois textos fixos
		"campaigns.go":              "q",     // quem chama passa texto fixo
		"keys.go":                   "campo", // job_keys ou release_keys
		"localadmin.go":             "q",     // lista fixa
		"machine_delete.go":         "t",     // lista fixa de tabelas
		"machine_history.go":        "table", // historyTable: duas tabelas
		"merge.go":                  "q",     // lista fixa
		"migrate.go":                "m.sql", // os arquivos embutidos
		"panel.go":                  "query", // changeUser: textos fixos
		"perf.go":                   "q.sql", // lista fixa
		"postgres.go":               "query", // latest: textos fixos
		"questions.go":              "order", // três ordens fixas
		"rekey.go":                  "q",     // EscrowKinds: lista fixa de tabelas
		"retention.go":              "sql",   // lista fixa
		"selfservicerequests.go":    "q",     // trechos fixos e a posição do parâmetro
		"selfservicesuggestions.go": "q",     // idem
	}
	fs := token.NewFileSet()
	files, _ := filepath.Glob("*.go")
	consts := map[string]bool{}
	var parsed []*ast.File
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		a, err := parser.ParseFile(fs, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		parsed = append(parsed, a)
		ast.Inspect(a, func(n ast.Node) bool {
			if g, ok := n.(*ast.GenDecl); ok && g.Tok == token.CONST {
				for _, s := range g.Specs {
					for _, n := range s.(*ast.ValueSpec).Names {
						consts[n.Name] = true
					}
				}
			}
			return true
		})
	}
	// partes devolve os pedaços que não são texto fixo.
	var partes func(e ast.Expr) []string
	partes = func(e ast.Expr) []string {
		switch x := e.(type) {
		case *ast.BasicLit:
			return nil
		case *ast.ParenExpr:
			return partes(x.X)
		case *ast.BinaryExpr:
			return append(partes(x.X), partes(x.Y)...)
		case *ast.Ident:
			if consts[x.Name] {
				return nil
			}
		}
		var b strings.Builder
		_ = printer.Fprint(&b, fs, e)
		return []string{b.String()}
	}
	n := 0
	for _, a := range parsed {
		ast.Inspect(a, func(nó ast.Node) bool {
			c, ok := nó.(*ast.CallExpr)
			if !ok {
				return true
			}
			s, ok := c.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			i, ok := map[string]int{"Query": 1, "QueryRow": 1, "Exec": 1, "Queue": 0}[s.Sel.Name]
			if !ok || len(c.Args) <= i {
				return true
			}
			n++
			pos := fs.Position(c.Pos())
			for _, p := range partes(c.Args[i]) {
				if montadas[filepath.Base(pos.Filename)] != p {
					t.Errorf("%s: a consulta leva %q, que não é texto fixo", pos, p)
				}
			}
			return true
		})
	}
	if n < 300 {
		t.Errorf("só %d consultas conferidas: a leitura do código mudou?", n)
	}
}

// "$1 = 0 OR id = $1" faz o PostgreSQL tratar o parâmetro como int4: um número maior que 2147483647 na URL
// virava erro interno, e não "não existe". O tipo vai escrito.
func TestParametroOpcionalComTipo(t *testing.T) {
	re := regexp.MustCompile(`\$\d+ (=|<>|>|<) 0\b`)
	files, _ := filepath.Glob("*.go")
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for i, l := range strings.Split(string(b), "\n") {
			if re.MatchString(l) {
				t.Errorf("%s:%d: escreva o tipo ($1::bigint = 0): %s", f, i+1, strings.TrimSpace(l))
			}
		}
	}
}
