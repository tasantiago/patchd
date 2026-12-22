package helpdesk

import "testing"

func TestCitaOQueMudou(t *testing.T) {
	for _, c := range []struct {
		texto, nome string
		quer        bool
	}{{"o Word fecha quando abro um arquivo", "Microsoft Word (16.0 → 16.1)", true}, {"não consigo assinar", "Assinador Digital", false}, {"o assinador não abre", "Assinador Digital 2.3", true},
		{"o windows está lento", "Microsoft Windows Desktop Runtime", false}, {"minha impressora", "Impressora do corredor", true}, {"erro 2024", "Suite 2024", false}, {"o pdf", "Leitor de PDF", false}, {"", "x", false}} {
		if got := Mentions(c.texto, c.nome); got != c.quer {
			t.Errorf("%q cita %q: %v", c.texto, c.nome, got)
		}
	}
}
