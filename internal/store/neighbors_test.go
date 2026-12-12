package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestVizinhosNoEstado(t *testing.T) {
	ctx := context.Background()
	testar := func(t *testing.T, st interface {
		SaveHostState(context.Context, string, *protocol.MachineState, string) error
		NeighborReports(context.Context) (map[string][]protocol.Neighbor, error)
		RetireMachine(context.Context, string, string, string) (bool, error)
	}, criar func(id string)) {
		agora := time.Now().UTC().Truncate(time.Second)
		for _, id := range []string{"bbbb-0001", "bbbb-0002", "bbbb-0003"} {
			criar(id)
		}
		viz := []protocol.Neighbor{{IP: "192.0.2.20", MAC: "aa:aa:aa:aa:aa:20", Ports: []int{445}, Source: protocol.NeighborARP, SeenAt: agora}}
		_ = st.SaveHostState(ctx, "bbbb-0001", &protocol.MachineState{CollectedAt: agora, Neighbors: viz}, "")
		_ = st.SaveHostState(ctx, "bbbb-0002", &protocol.MachineState{CollectedAt: agora}, "")
		_ = st.SaveHostState(ctx, "bbbb-0003", &protocol.MachineState{CollectedAt: agora, Neighbors: viz}, "")
		if _, err := st.RetireMachine(ctx, "bbbb-0003", "t", "teste"); err != nil {
			t.Fatal(err)
		}
		got, err := st.NeighborReports(ctx)
		if err != nil || len(got) != 1 || len(got["bbbb-0001"]) != 1 || got["bbbb-0001"][0].MAC != "aa:aa:aa:aa:aa:20" || !got["bbbb-0001"][0].SeenAt.Equal(agora) {
			t.Fatalf("vizinhos: %+v %v", got, err)
		}
	}
	t.Run("memória", func(t *testing.T) {
		m := NewMemory()
		testar(t, m, func(id string) { _, _ = m.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}) })
	})
	t.Run("banco", func(t *testing.T) {
		pool := bancoDeTeste(t)
		if err := Migrate(ctx, pool, silencioso()); err != nil {
			t.Fatal(err)
		}
		testar(t, NewPostgres(pool), func(id string) {
			if _, err := pool.Exec(ctx, `INSERT INTO machines (id, last_seen_at) VALUES ($1, now())`, id); err != nil {
				t.Fatal(err)
			}
		})
	})
}
