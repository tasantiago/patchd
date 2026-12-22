package diag

import (
	"errors"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O wevtutil aceita as duas consultas (num registro que todo Windows tem); e, onde o das partidas existe, a
// leitura inteira. O Windows Server não o tem.
func TestPartidaNoWindowsDeVerdade(t *testing.T) {
	c := New("", nil, nil)
	for _, q := range []string{bootQuery, bootSlowQuery} {
		if _, err := events(t.Context(), c, "System", q, bootWindow, 5); err != nil {
			t.Errorf("consulta recusada: %s: %v", q, err)
		}
	}
	fn, err := winBootBlock(t.Context(), c)
	if _, e := c.Run.Run(t.Context(), system32("wevtutil.exe"), "gl", bootLog); e != nil {
		if !errors.Is(err, errNotHere) || fn != nil {
			t.Errorf("sem o registro, é \"não se aplica\", e não falha: %v", err)
		}
		t.Skip("este Windows não tem o registro das partidas:", e)
	}
	if err != nil && !errors.Is(err, errNotHere) {
		t.Fatal(err)
	}
	if fn != nil {
		var d protocol.Diagnosis
		fn(&d)
		t.Logf("%+v", d.Boot)
	}
}
