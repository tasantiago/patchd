package jobs_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// O nome do valor de registro de uma pergunta conta em caracteres, como o formulário e a
// mensagem ("até 128 caracteres"): 128 com acento passam (são mais de 128 bytes).
func TestNomeDoValorEmCaracteres(t *testing.T) {
	p := jobs.QueryParams{Sensor: jobs.SensorRegistry, Arg: `HKLM\SOFTWARE\Exemplo`, Name: strings.Repeat("ç", 128)}
	raw, _ := json.Marshal(p)
	if _, err := jobs.ParseQueryParams(raw); err != nil {
		t.Fatalf("128 caracteres com acento: %v", err)
	}
	p.Name += "ç"
	raw, _ = json.Marshal(p)
	if _, err := jobs.ParseQueryParams(raw); err == nil {
		t.Error("129 caracteres: aceito")
	}
}

// Guarda: texto digitado no painel (nome, motivo, nota, descrição, título, rótulo, detalhe,
// mensagem) se mede em caracteres, como o maxlength do formulário; len() conta bytes, e um
// texto com acentos perto do limite passava no navegador e voltava recusado (corrigido em
// vários lugares em 11/12/2026). Um len() novo sobre esses nomes quebra este teste: use
// utf8.RuneCountInString, ou ponha o caso abaixo com o motivo.
func TestTextoDigitadoSeMedeEmCaracteres(t *testing.T) {
	permitidos := map[string]string{
		"internal/api/scripts.go":          "nome de arquivo do bundle, só ASCII (bundle.ValidEntry)",
		"internal/thirdparty/lifecycle.go": "dados do manifesto do repositório, não do formulário",
		"internal/thirdparty/manifest.go":  "dados do manifesto do repositório, não do formulário",
	}
	padrao := regexp.MustCompile(`len\((strings\.TrimSpace\()?[A-Za-z_.]*([Nn]ame|[Rr]eason|[Nn]ote|[Dd]escription|[Tt]itle|[Ll]abel|[Mm]otivo|[Nn]ota|[Dd]etail|[Mm]essage)\)?\) *(>|>=|<|<=) *[0-9]+`)
	raiz := filepath.Join("..", "..")
	vistos := 0
	for _, dir := range []string{"internal", "cmd"} {
		_ = filepath.WalkDir(filepath.Join(raiz, dir), func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			vistos++
			rel, _ := filepath.Rel(raiz, path)
			rel = filepath.ToSlash(rel)
			if _, ok := permitidos[rel]; ok {
				return nil
			}
			b, err := os.ReadFile(path) // #nosec G304 -- os arquivos do próprio repositório
			if err != nil {
				return err
			}
			for i, linha := range strings.Split(string(b), "\n") {
				if m := padrao.FindString(linha); m != "" {
					t.Errorf("%s:%d: %s conta bytes; texto digitado se mede em caracteres (utf8.RuneCountInString)", rel, i+1, m)
				}
			}
			return nil
		})
	}
	if vistos < 100 {
		t.Fatalf("poucos arquivos lidos (%d)", vistos)
	}
}
