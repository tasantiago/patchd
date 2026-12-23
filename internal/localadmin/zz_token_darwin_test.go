package localadmin

import (
	"os"
	"testing"

	"github.com/tasantiago/patchd/internal/adminpw"
	"github.com/tasantiago/patchd/internal/hoststate"
)

func TestSondaToken(t *testing.T) {
	conta, velha := os.Getenv("SONDA_CONTA"), os.Getenv("SONDA_SENHA")
	if conta == "" {
		t.Skip()
	}
	m := macSupport{exec: runInput, users: hoststate.LoggedUsers}
	nova := adminpw.Generate()
	tem, err := m.hasToken(t.Context(), conta)
	t.Log("token antes:", tem, err)
	d, err := m.set(t.Context(), conta, nova, nil)
	t.Logf("sem a de antes: %q %v", d, err)
	d, err = m.set(t.Context(), conta, nova, []string{velha})
	t.Logf("com a de antes: %q %v", d, err)
	tem, err = m.hasToken(t.Context(), conta)
	t.Log("token depois:", tem, err, "vale:", m.works(t.Context(), conta, nova) == nil)
}
