package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/protocol"
)

func testarMudancasDaBIOS(t *testing.T, st interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	AddBIOSChanges(ctx context.Context, machineID string, at time.Time, changes []bioschange.Change) error
	BIOSChanges(ctx context.Context, f BIOSChangeFilter) ([]BIOSChange, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
}) {
	ctx, hora := t.Context(), time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	for _, id := range []string{"bios-a", "bios-b"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "windows"}}); err != nil {
			t.Fatal(err)
		}
	}
	fora := bioschange.Change{Name: "USB Storage Boot", From: "Disable", To: "Enable\x00", Weaker: true, Cause: bioschange.Outside}
	nosso := bioschange.Change{Name: "Wake On LAN", From: "Disable", To: "Boot to Hard Drive", Cause: bioschange.ByPatchd, Job: 7}
	if err := st.AddBIOSChanges(ctx, "bios-a", hora.Add(-time.Hour), []bioschange.Change{nosso}); err != nil {
		t.Fatal(err)
	}
	if err := st.AddBIOSChanges(ctx, "bios-b", hora, []bioschange.Change{fora, nosso}); err != nil {
		t.Fatal(err)
	}
	conta := func(f BIOSChangeFilter, quer int) []BIOSChange {
		t.Helper()
		l, err := st.BIOSChanges(ctx, f)
		if err != nil || len(l) != quer {
			t.Fatalf("%+v: %d %v, quero %d", f, len(l), err, quer)
		}
		return l
	}
	if l := conta(BIOSChangeFilter{}, 3); l[0].Job != 7 || l[0].MachineID != "bios-b" || !l[0].At.Equal(hora) || l[1].Name != fora.Name || !l[1].Weaker || l[2].MachineID != "bios-a" {
		t.Errorf("%+v", l)
	}
	conta(BIOSChangeFilter{MachineID: "bios-a"}, 1)
	conta(BIOSChangeFilter{Since: hora.Add(-time.Minute)}, 2)
	conta(BIOSChangeFilter{Weaker: true, Cause: bioschange.Outside}, 1)
	conta(BIOSChangeFilter{Cause: bioschange.ByVersion}, 0)
	conta(BIOSChangeFilter{Limit: 1}, 1)
	if ok, err := st.RetireMachine(ctx, "bios-b", "teste", "ana"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	conta(BIOSChangeFilter{}, 1)
	conta(BIOSChangeFilter{MachineID: "bios-b"}, 2)
}

func TestMudancasDaBIOSMemoria(t *testing.T) { testarMudancasDaBIOS(t, NewMemory()) }

func TestMudancasDaBIOSPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarMudancasDaBIOS(t, NewPostgres(pool))
}
