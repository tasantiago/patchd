package jobs

import (
	"testing"
	"time"
)

// O reinício pedido pela TI (docs/macos.md) leva os campos novos só quando valem: um agente anterior recusa o que não conhece.
func TestParametrosDoReinicioPedido(t *testing.T) {
	raw, err := RebootAskedParamsJSON(15*time.Minute, false)
	if err != nil || string(raw) != `{"delay_minutes":15,"asked":true}` {
		t.Errorf("pedido: %s %v", raw, err)
	}
	raw, err = RebootAskedParamsJSON(5*time.Minute, true)
	if err != nil || string(raw) != `{"delay_minutes":5,"asked":true,"force":true}` {
		t.Errorf("forçado: %s %v", raw, err)
	}
	if raw, err = RebootParamsJSON(15 * time.Minute); err != nil || string(raw) != `{"delay_minutes":15}` {
		t.Errorf("o de sempre mudou: %s %v", raw, err)
	}
	if _, err := ParseRebootParams([]byte(`{"delay_minutes":15,"force":true}`)); err == nil {
		t.Error("forçado sem ter sido pedido")
	}
	if _, err := RebootAskedParamsJSON(3*time.Hour, false); err == nil {
		t.Error("aviso fora dos limites")
	}
}
