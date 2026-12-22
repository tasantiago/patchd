package diag

import (
	"errors"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A consulta de verdade: onde o registro existe, ela não pode ser recusada pelo wevtutil. Quantas
// partidas ele tem depende do computador.
func TestPartidaNoWindowsDeVerdade(t *testing.T) {
	c := New("", nil, nil)
	if _, err := c.Run.Run(t.Context(), system32("wevtutil.exe"), "gl", bootLog); err != nil {
		t.Skip("este Windows não tem o registro das partidas:", err)
	}
	for _, q := range []string{"(EventID=100)", "(EventID>=101 and EventID<=110)"} {
		l, err := events(t.Context(), c, bootLog, q, bootWindow, 20)
		if err != nil {
			t.Errorf("%s: %v", q, err)
		}
		t.Logf("%s: %d eventos", q, len(l))
	}
	fn, err := winBootBlock(t.Context(), c)
	if err != nil && !errors.Is(err, errNotHere) {
		t.Fatal(err)
	}
	if fn != nil {
		var d protocol.Diagnosis
		fn(&d)
		t.Logf("%+v", d.Boot)
	}
}
