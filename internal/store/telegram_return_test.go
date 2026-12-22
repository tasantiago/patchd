package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoVolta interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	WatchReturn(ctx context.Context, w TelegramReturnWatch) (bool, error)
	ReturnWatches(ctx context.Context) ([]TelegramReturnWatch, error)
	UnwatchReturn(ctx context.Context, machineID string, telegramID int64) error
}

func testarVolta(t *testing.T, st contratoVolta) {
	ctx, agora := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	if _, err := st.SaveInventory(ctx, "volta", protocol.InventoryReport{SchemaVersion: 1, Hash: "volta"}); err != nil {
		t.Fatal(err)
	}
	poe := func(m string, tg int64, at time.Time) bool {
		t.Helper()
		ok, err := st.WatchReturn(ctx, TelegramReturnWatch{MachineID: m, TelegramID: tg, CreatedAt: at, ExpiresAt: at.Add(time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if poe("sumiu", 1, agora) || !poe("volta", 1, agora) || !poe("volta", 2, agora.Add(-time.Minute)) || !poe("volta", 1, agora.Add(time.Minute)) {
		t.Error("gravar")
	}
	l, err := st.ReturnWatches(ctx)
	if err != nil || len(l) != 2 || l[0].TelegramID != 2 || !l[1].CreatedAt.Equal(agora.Add(time.Minute)) || !l[1].ExpiresAt.Equal(agora.Add(61*time.Minute)) || l[0].LastSeen.IsZero() {
		t.Fatalf("%+v %v", l, err)
	}
	if err := st.UnwatchReturn(ctx, "volta", 2); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.ReturnWatches(ctx); len(l) != 1 || l[0].TelegramID != 1 {
		t.Errorf("%+v", l)
	}
}

func TestVoltaMemoria(t *testing.T) { testarVolta(t, NewMemory()) }

func TestVoltaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarVolta(t, NewPostgres(pool))
}
