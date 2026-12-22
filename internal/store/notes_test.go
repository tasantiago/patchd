package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoAnotacoes interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	AddMachineNote(ctx context.Context, n MachineNote) (int64, bool, error)
	MachineNotes(ctx context.Context, machineID string) ([]MachineNote, error)
	PinMachineNote(ctx context.Context, machineID string, id int64, pinned bool) (bool, error)
	RemoveMachineNote(ctx context.Context, machineID string, id int64, by string, at time.Time) (bool, error)
}

func testarAnotacoes(t *testing.T, st contratoAnotacoes) {
	ctx, agora := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	for _, m := range []string{"nota-a", "nota-b"} {
		if _, err := st.SaveInventory(ctx, m, protocol.InventoryReport{SchemaVersion: 1, Hash: m}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := st.AddMachineNote(ctx, MachineNote{MachineID: "sumiu", At: agora, By: "ana", Text: "x"}); ok || err != nil {
		t.Error("máquina que não existe", ok, err)
	}
	var ids []int64
	for _, x := range []string{"primeira\x00", "segunda"} {
		id, ok, err := st.AddMachineNote(ctx, MachineNote{MachineID: "nota-a", At: agora, By: "ana", Text: x, Pinned: x == "segunda"})
		if !ok || err != nil {
			t.Fatal(ok, err)
		}
		ids = append(ids, id)
	}
	l, err := st.MachineNotes(ctx, "nota-a")
	if err != nil || len(l) != 2 || l[0].Text != "segunda" || !l[0].Pinned || l[1].Text != "primeira\uFFFD" || l[1].By != "ana" || !l[1].At.Equal(agora) {
		t.Fatalf("%+v %v", l, err)
	}
	// O ID de uma máquina não mexe na outra.
	for _, f := range []func(string) (bool, error){
		func(m string) (bool, error) { return st.PinMachineNote(ctx, m, ids[0], true) },
		func(m string) (bool, error) { return st.RemoveMachineNote(ctx, m, ids[1], "bia", agora) },
	} {
		if ok, _ := f("nota-b"); ok {
			t.Error("de outra máquina")
		}
		if ok, err := f("nota-a"); !ok || err != nil {
			t.Error(ok, err)
		}
	}
	if ok, _ := st.RemoveMachineNote(ctx, "nota-a", ids[1], "bia", agora); ok {
		t.Error("apagar de novo")
	}
	if l, _ := st.MachineNotes(ctx, "nota-a"); len(l) != 1 || l[0].ID != ids[0] || !l[0].Pinned {
		t.Errorf("%+v", l)
	}
}

func TestAnotacoesMemoria(t *testing.T) { testarAnotacoes(t, NewMemory()) }

func TestAnotacoesPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarAnotacoes(t, NewPostgres(pool))
}
