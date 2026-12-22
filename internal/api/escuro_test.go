package api

import (
	"testing"

	"github.com/tasantiago/patchd/internal/ui"
)

// No escuro, o texto e o fundo de cada regra do painel se leem.
func TestEscuroLegivel(t *testing.T) {
	for _, r := range ui.LowContrast(darkCSS(), 4.5) {
		t.Errorf("pouco contraste no modo escuro: %s", r)
	}
	if n := len(darkCSS()); n < 20_000 || n > len(panelCSS) {
		t.Errorf("tamanho: %d de %d", n, len(panelCSS))
	}
}
