package api

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/siem"
)

// Uma regra que espera uma ação que o patchd não manda nunca dispara, e ninguém percebe.
func TestRegrasDeDeteccaoUsamAcoesQueExistem(t *testing.T) {
	existe := map[string]bool{}
	for _, a := range auditActions {
		existe[a.Key] = true
	}
	for a := range siem.Labels {
		existe[a] = true
	}
	for _, c := range posture.Checks {
		existe[siem.PostureAction(c.ID, true)] = true
	}
	files, _ := filepath.Glob("../../docs/siem/*.yml")
	if len(files) < 4 {
		t.Fatalf("regras: %v", files)
	}
	acao, id, nome, usa := regexp.MustCompile(`event\.action: (?:\[([^\]]+)\]|([^,}\n]+))`), regexp.MustCompile(`(?m)^id: (\S+)$`), regexp.MustCompile(`(?m)^name: (\S+)$`), regexp.MustCompile(`(?m)^  rules: \[([^\]]+)\]`)
	var ids, nomes, usados []string
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n")) // no Windows, o git troca o fim de linha
		n := 0
		for _, m := range acao.FindAllStringSubmatch(string(b), -1) {
			for _, a := range strings.Split(m[1]+m[2], ",") {
				if n++; !existe[strings.TrimSpace(a)] {
					t.Errorf("%s: a ação %q não existe", filepath.Base(f), strings.TrimSpace(a))
				}
			}
		}
		if n == 0 {
			t.Errorf("%s: nenhuma ação", f)
		}
		for _, x := range []struct {
			re *regexp.Regexp
			to *[]string
		}{{id, &ids}, {nome, &nomes}} {
			for _, m := range x.re.FindAllStringSubmatch(string(b), -1) {
				if slices.Contains(*x.to, m[1]) {
					t.Errorf("%s: %s repetido", filepath.Base(f), m[1])
				}
				*x.to = append(*x.to, m[1])
			}
		}
		for _, m := range usa.FindAllStringSubmatch(string(b), -1) {
			usados = append(usados, strings.Split(m[1], ", ")...)
		}
	}
	for _, u := range usados {
		if !slices.Contains(nomes, u) {
			t.Errorf("a correlação usa a regra %q, que não existe", u)
		}
	}
}
