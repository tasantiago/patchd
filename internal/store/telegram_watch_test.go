package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoTGWatch interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	WatchTelegramJob(ctx context.Context, w TelegramJobWatch) error
	TelegramJobWatches(ctx context.Context, limit int) ([]TelegramJobWatch, error)
	DeleteTelegramJobWatch(ctx context.Context, jobID int64) error
}

// Os jobs pedidos pelo robô esperando o resultado: o mais antigo primeiro, o mesmo job uma
// vez só (fica o primeiro), o limite e a remoção.
func testarTGWatch(t *testing.T, st contratoTGWatch) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := st.SaveInventory(ctx, "maq-tg", protocol.InventoryReport{SchemaVersion: 1, Hash: "maq-tg"}); err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for range 3 {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: "maq-tg", Type: "rescan", CreatedBy: "thyago", NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: `{"id":` + itoa(id) + `}`, Signature: "sig"}}); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	if l, err := st.TelegramJobWatches(ctx, 10); err != nil || len(l) != 0 {
		t.Fatalf("vazio: %v %v", l, err)
	}
	// O terceiro job entra primeiro (mais antigo); o primeiro, depois.
	for i, w := range []TelegramJobWatch{
		{JobID: ids[2], MachineID: "maq-tg", TelegramID: 81, CreatedAt: agora.Add(-time.Hour)},
		{JobID: ids[0], MachineID: "maq-tg", TelegramID: 82, CreatedAt: agora},
		{JobID: ids[0], MachineID: "maq-tg", TelegramID: 99, CreatedAt: agora}, // repetido: fica o primeiro
		{JobID: ids[1], MachineID: "maq-tg", TelegramID: 81, CreatedAt: agora.Add(time.Minute)},
	} {
		if err := st.WatchTelegramJob(ctx, w); err != nil {
			t.Fatalf("%d: %v", i, err)
		}
	}
	l, err := st.TelegramJobWatches(ctx, 10)
	if err != nil || len(l) != 3 || l[0].JobID != ids[2] || l[1].JobID != ids[0] || l[1].TelegramID != 82 || l[2].JobID != ids[1] {
		t.Fatalf("lista: %+v %v", l, err)
	}
	if !l[0].CreatedAt.Equal(agora.Add(-time.Hour)) || l[0].MachineID != "maq-tg" {
		t.Errorf("campos: %+v", l[0])
	}
	if l, _ := st.TelegramJobWatches(ctx, 2); len(l) != 2 {
		t.Errorf("limite: %d", len(l))
	}
	if err := st.DeleteTelegramJobWatch(ctx, ids[0]); err != nil {
		t.Fatal(err)
	}
	if err := st.DeleteTelegramJobWatch(ctx, 999999); err != nil {
		t.Errorf("apagar inexistente: %v", err)
	}
	if l, _ := st.TelegramJobWatches(ctx, 10); len(l) != 2 || l[0].JobID != ids[2] || l[1].JobID != ids[1] {
		t.Errorf("depois de apagar: %+v", l)
	}
}

func TestTGWatchMemoria(t *testing.T) { testarTGWatch(t, NewMemory()) }

func TestTGWatchPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarTGWatch(t, NewPostgres(pool))
}
