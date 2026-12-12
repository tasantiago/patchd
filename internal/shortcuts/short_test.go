package shortcuts

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O detalhe de um erro qualquer (várias linhas, tabulação, bytes inválidos, caracteres
// de formatação, muito longo) cabe no relato: senão o agente não manda relato nenhum.
func TestDetalheDoErroCabeNoRelato(t *testing.T) {
	casos := []string{
		"acesso negado\r\nlinha dois",
		"caminho\tcom\ttabulação",
		"nome \xff\xfe inválido",
		"marca\u200binvisível \u202e invertida",
		"já tem � substituição",
		"campainha\x07 e esc\x1b[31m",
		strings.Repeat("Não foi possível aplicar o atalho ", 40),
		"",
	}
	for _, c := range casos {
		d := short("Não foi possível aplicar: " + c)
		if !utf8.ValidString(d) || utf8.RuneCountInString(d) > 200 {
			t.Errorf("short(%q) = %q fora do limite", c, d)
		}
		res := protocol.StandardizationResult{
			Revision: strings.Repeat("a", 64),
			Items:    []protocol.StandardShortcutResult{{Name: "Portal", State: "conflito", Detail: d}},
		}
		if err := res.Check(); err != nil {
			t.Errorf("relato com o detalhe de %q recusado: %v", c, err)
		}
	}
	if got := short("  a\nb  "); got != "a b" {
		t.Errorf("short = %q, quer %q", got, "a b")
	}
}
