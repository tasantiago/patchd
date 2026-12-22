package helpdesk

import "testing"

func TestQuemLigou(t *testing.T) {
	for busca, quer := range map[string]bool{"maria conc": true, "CONCEIÇÃO maria": true, "conceicao": true, "maria.conc": true, "exemplo": true, "maria souza": false, "": false, "  ": false} {
		if got := Matches(busca, "Maria da Conceição", `EXEMPLO\maria.conceicao`); got != quer {
			t.Errorf("%q: %v", busca, got)
		}
	}
}
