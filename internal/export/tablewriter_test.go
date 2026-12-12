package export

import (
	"bytes"
	"strings"
	"testing"
	"time"
)

// A tabela em fluxo (o CSV das perguntas): o mesmo BOM, separador, fim de linha e proteção
// contra fórmulas da Table, e a linha de quem chama fica como estava.
func TestTabelaEmFluxo(t *testing.T) {
	var b bytes.Buffer
	tw, err := NewTable(&b, []string{"maquina", "achado"})
	if err != nil {
		t.Fatal(err)
	}
	linha := []string{"PREDIO-TESTE-01", `=HYPERLINK("http://x","clique")`}
	if err := tw.Row(linha...); err != nil {
		t.Fatal(err)
	}
	if err := tw.Row("pc-2", "+1;2"); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if linha[1] != `=HYPERLINK("http://x","clique")` {
		t.Errorf("a linha de quem chama mudou: %q", linha[1])
	}
	out := b.String()
	if !strings.HasPrefix(out, BOM+"maquina;achado\r\n") {
		t.Errorf("cabeçalho: %q", out[:min(len(out), 40)])
	}
	if !strings.Contains(out, `PREDIO-TESTE-01;"'=HYPERLINK(""http://x"",""clique"")"`) || !strings.Contains(out, `"'+1;2"`) {
		t.Errorf("fórmula sem neutralizar:\n%s", out)
	}
	if When(time.Time{}) != "" || When(time.Date(2026, 12, 11, 22, 5, 0, 0, time.UTC)) != "2026-12-11 22:05:00" {
		t.Error("When")
	}
}
