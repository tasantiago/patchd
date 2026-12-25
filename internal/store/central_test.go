package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoCentral interface {
	SaveInventory(ctx context.Context, machineID string, r protocol.InventoryReport) (bool, error)
	SaveHostState(ctx context.Context, id string, state *protocol.MachineState, addr string) error
	CentralsGone(ctx context.Context) ([]CentralGone, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
}

// Quem mandou no último estado que a Central sumiu está na lista, do mais recente para o mais antigo; quem a tem de volta, ou foi aposentado, não.
func testarCentraisSumidas(t *testing.T, st contratoCentral) {
	ctx, ids := context.Background(), []string{"60ef97e4-0001", "60ef97e4-0002", "60ef97e4-0003"}
	agora := time.Now().UTC().Truncate(time.Microsecond)
	estado := func(id string, c *protocol.CentralGone) {
		t.Helper()
		if err := st.SaveHostState(ctx, id, &protocol.MachineState{CollectedAt: agora, Central: c}, ""); err != nil {
			t.Fatal(err)
		}
	}
	lista := func() []CentralGone {
		t.Helper()
		l, err := st.CentralsGone(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	for i, nome := range []string{"LAB-01", "", "LAB-03"} {
		if _, err := st.SaveInventory(ctx, ids[i], protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + ids[i], CollectedAt: agora, OS: protocol.OSInfo{Hostname: nome}}); err != nil {
			t.Fatal(err)
		}
	}
	estado(ids[0], &protocol.CentralGone{Since: agora.Add(-2 * time.Hour), Reason: "o arquivo contém um vírus"})
	estado(ids[1], &protocol.CentralGone{Since: agora.Add(-time.Hour)})
	estado(ids[2], nil)
	l := lista()
	if len(l) != 2 || l[0].MachineID != ids[1] || l[0].Hostname != "" || l[1].Hostname != "LAB-01" || l[1].Reason != "o arquivo contém um vírus" || !l[1].Since.Equal(agora.Add(-2*time.Hour)) || l[1].LastSeenAt.IsZero() {
		t.Fatalf("%+v", l)
	}
	estado(ids[1], nil)
	if l := lista(); len(l) != 1 || l[0].MachineID != ids[0] {
		t.Errorf("a que voltou: %+v", l)
	}
	if ok, err := st.RetireMachine(ctx, ids[0], "trocada", "ana"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if l := lista(); len(l) != 0 {
		t.Errorf("a aposentada: %+v", l)
	}
}

func TestCentraisSumidasMemoria(t *testing.T) { testarCentraisSumidas(t, NewMemory()) }

func TestCentraisSumidasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarCentraisSumidas(t, NewPostgres(pool))
}
