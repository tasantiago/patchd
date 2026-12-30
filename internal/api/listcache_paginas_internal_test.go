package api

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// listCounter conta quantas vezes a lista do Inventário foi lida do banco.
type listCounter struct {
	Store
	n int
}

func (s *listCounter) InventoryList(context.Context) ([]store.InventoryRow, error) {
	s.n++
	return []store.InventoryRow{{ID: "pc-1"}}, nil
}

// A tela usa a cópia; quem decide algo (formulário, campanha, robô) lê sempre do banco.
func TestSoATelaUsaACopiaDaLista(t *testing.T) {
	st := &listCounter{}
	a := &api{store: st, now: time.Now}
	a.invList.ttl = time.Minute
	read := func(ctx context.Context) {
		t.Helper()
		if rows, err := a.fleetRows(ctx); err != nil || len(rows) != 1 {
			t.Fatalf("lista = %v, %v", rows, err)
		}
	}
	screen := context.WithValue(t.Context(), screenRead{}, true)
	read(screen)
	read(screen)
	if st.n != 1 {
		t.Errorf("duas telas seguidas leram o banco %d vezes, quer 1", st.n)
	}
	read(t.Context())
	read(t.Context())
	if st.n != 3 {
		t.Errorf("quem decide algo leu a cópia: %d leituras do banco, quer 3", st.n)
	}
	a.listChanged()
	if read(screen); st.n != 4 {
		t.Errorf("depois de um formulário, a tela leu a cópia velha (%d leituras, quer 4)", st.n)
	}
}
