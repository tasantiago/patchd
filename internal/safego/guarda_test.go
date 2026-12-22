package safego

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// No servidor, toda goroutine nasce por este pacote, ou está aqui com o motivo: um pânico numa goroutine
// solta derruba o processo inteiro.
func TestServidorSemGoroutineSolta(t *testing.T) {
	soltas := map[string]int{
		"cmd/server/http.go":                1, // o Serve do net/http, que já recupera cada requisição
		"cmd/server/canal.go":               1, // só espera o fim do ctx
		"cmd/server/fleet.go":               3, // cada máquina passa pelo Try; as outras duas só movem a fila
		"cmd/server/catalog_ubuntu.go":      1, // cada aviso passa pelo Try
		"internal/api/shield.go":            1, // idem, cada gravação
		"internal/api/telegram_bot.go":      1, // cada passada pelo Do
		"internal/wucache/wucache.go":       1, // o download pelo Try
		"internal/wucache/queue.go":         1, // idem
		"internal/repocache/repocache.go":   1, // idem
		"internal/srvhealth/activity.go":    1, // uma consulta de texto fixo ao banco
		"internal/store/applebusiness.go":   1, // só o ping da trava
		"internal/descoberta/descoberta.go": 1, // só abre e fecha conexões TCP
	}
	fs := token.NewFileSet()
	for _, dir := range []string{"cmd/server", "internal/api", "internal/alerts", "internal/canal", "internal/store", "internal/wucache", "internal/repocache",
		"internal/srvhealth", "internal/campaign", "internal/selfservice", "internal/tela", "internal/descoberta", "internal/tpfetch", "internal/settings",
		"internal/integrations/applebusiness", "internal/integrations/visionone"} {
		files, _ := filepath.Glob(filepath.Join("../..", dir, "*.go"))
		if len(files) == 0 {
			t.Errorf("%s: sem arquivos", dir)
		}
		for _, f := range files {
			if strings.HasSuffix(f, "_test.go") {
				continue
			}
			a, err := parser.ParseFile(fs, f, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			ast.Inspect(a, func(x ast.Node) bool {
				if _, ok := x.(*ast.GoStmt); ok {
					n++
				}
				return true
			})
			if nome := dir + "/" + filepath.Base(f); n != soltas[nome] {
				t.Errorf("%s: %d goroutine(s) soltas, a lista diz %d: use safego.Loop ou safego.Go", nome, n, soltas[nome])
			}
		}
	}
}
