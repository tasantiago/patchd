package store

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Uma tabela que guarde envelope da chave de guarda e fique fora da troca perderia o que tem.
func TestTodaTabelaDaGuardaTroca(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	rows, err := pool.Query(t.Context(), `SELECT table_name::text FROM information_schema.columns WHERE table_schema = current_schema() AND column_name = 'escrow_key_id' ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	no, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	var aqui []string
	for _, k := range EscrowKinds {
		aqui = append(aqui, k.table)
	}
	slices.Sort(aqui)
	if !slices.Equal(no, aqui) {
		t.Errorf("no banco %v, na troca %v", no, aqui)
	}
}
