package buildinfo

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// O que o CI e a imagem trazem de fora fica preso a um conteúdo, e não a um nome que o dono pode
// apontar para outra coisa: foi assim que ações populares do GitHub já levaram segredo de quem as usava.
func TestCadeiaDeSuprimentosFixada(t *testing.T) {
	// No Windows, o git pode baixar os arquivos com CRLF.
	read := func(f string) string {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	fluxos, err := filepath.Glob("../../.github/workflows/*.yml")
	if err != nil || len(fluxos) == 0 {
		t.Skip("sem a pasta .github (pacote de revisão)")
	}
	usa := regexp.MustCompile(`(?m)^\s*-?\s*uses:\s*(.+)$`)
	fixa := regexp.MustCompile(`^[\w.-]+/[\w./-]+@[0-9a-f]{40} # v\d+(\.\d+){2}$`)
	for _, f := range fluxos {
		b := read(f)
		for _, m := range usa.FindAllStringSubmatch(b, -1) {
			if !fixa.MatchString(strings.TrimSpace(m[1])) {
				t.Errorf("%s: %q: fixe a ação pelo commit, com a versão no comentário (@SHA # v1.2.3)", filepath.Base(f), m[1])
			}
		}
		if !strings.Contains(b, "\npermissions:\n  contents: read\n") {
			t.Errorf("%s: o token do CI tem de ser só de leitura (permissions: contents: read)", filepath.Base(f))
		}
		if strings.Contains(b, "pull_request_target") {
			t.Errorf("%s: pull_request_target roda o código de quem manda a PR com os segredos do repositório", filepath.Base(f))
		}
	}
	// As imagens de base dizem a versão inteira do Go, a mesma do go.mod.
	versao := regexp.MustCompile(`(?m)^go (\S+)$`).FindStringSubmatch(read("../../go.mod"))
	if versao == nil {
		t.Fatal("go.mod sem a versão do Go")
	}
	for _, f := range []string{"../../deploy/Dockerfile", "../../Dockerfile.dev"} {
		if !strings.Contains(read(f), "FROM docker.io/library/golang:"+versao[1]+"-") {
			t.Errorf("%s não usa o Go %s do go.mod", f, versao[1])
		}
	}
}
