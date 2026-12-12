package api

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Toda ação que o código grava na auditoria tem rótulo (a tela, o CSV e o aviso de segurança
// mostram o rótulo; sem ele, a chave crua). Varre o código de internal/ e cmd/ atrás das ações
// escritas por extenso; as montadas na hora (cli.*, prefixos terminados em ".") ficam de fora.
func TestTodaAcaoDaAuditoriaTemRotulo(t *testing.T) {
	chamada := regexp.MustCompile(`\b(?:audit|auditAs)\([^"\n]*"([a-z_]+\.[a-z_.]+)"`)
	campo := regexp.MustCompile(`Action: *"([a-z_]+\.[a-z_.]+)"`)
	var achadas []string
	for _, raiz := range []string{"../../internal", "../../cmd"} {
		err := filepath.WalkDir(raiz, func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".go") || strings.HasSuffix(p, "_test.go") {
				return err
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			for _, re := range []*regexp.Regexp{chamada, campo} {
				for _, m := range re.FindAllStringSubmatch(string(b), -1) {
					if a := m[1]; !strings.HasSuffix(a, ".") && !strings.HasPrefix(a, "cli.") && !slices.Contains(achadas, a) {
						achadas = append(achadas, a)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(achadas) < 50 {
		t.Fatalf("a varredura achou só %d ações: a expressão parou de casar com o código?", len(achadas))
	}
	slices.Sort(achadas)
	for _, a := range achadas {
		if AuditLabel(a) == a {
			t.Errorf("ação da auditoria sem rótulo em auditActions: %s", a)
		}
	}
}
