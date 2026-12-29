package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func testarMinimas(t *testing.T, st interface {
	BIOSMinimums(ctx context.Context) ([]BIOSMinimum, error)
	SetBIOSMinimum(ctx context.Context, m BIOSMinimum) error
	DeleteBIOSMinimum(ctx context.Context, model string) (bool, error)
}) {
	ctx, hora := t.Context(), time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if l, err := st.BIOSMinimums(ctx); err != nil || len(l) != 0 {
		t.Fatalf("vazio: %v %v", l, err)
	}
	hp := BIOSMinimum{Model: "hp prodesk 600 g5", Name: "HP ProDesk 600 G5", Version: "R07 Ver. 02.15.01", Released: time.Date(2023, 5, 2, 0, 0, 0, 0, time.UTC), SetBy: "ana", SetAt: hora}
	dell := BIOSMinimum{Model: "dell optiplex 7090", Name: "Dell OptiPlex 7090", Version: "1.21.0", SetBy: "ana", SetAt: hora}
	for _, m := range []BIOSMinimum{hp, dell} {
		if err := st.SetBIOSMinimum(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	hp.Version, hp.Released, hp.SetBy = "R07 Ver. 02.19.00", time.Date(2025, 8, 1, 0, 0, 0, 0, time.UTC), "rui"
	if err := st.SetBIOSMinimum(ctx, hp); err != nil {
		t.Fatal(err)
	}
	for _, m := range []BIOSMinimum{{Version: "1"}, {Model: "x"}} {
		if st.SetBIOSMinimum(ctx, m) == nil {
			t.Errorf("aceitou %+v", m)
		}
	}
	l, err := st.BIOSMinimums(ctx)
	if err != nil || len(l) != 2 {
		t.Fatalf("%v %v", l, err)
	}
	for i, quer := range []BIOSMinimum{dell, hp} {
		if g := l[i]; g.Model != quer.Model || g.Name != quer.Name || g.Version != quer.Version || !g.Released.Equal(quer.Released) || g.SetBy != quer.SetBy || !g.SetAt.Equal(hora) {
			t.Errorf("%+v, quero %+v", g, quer)
		}
	}
	if ok, err := st.DeleteBIOSMinimum(ctx, dell.Model); err != nil || !ok {
		t.Error(ok, err)
	}
	if ok, err := st.DeleteBIOSMinimum(ctx, dell.Model); err != nil || ok {
		t.Error("tirou duas vezes", err)
	}
	if l, _ = st.BIOSMinimums(ctx); len(l) != 1 {
		t.Errorf("%v", l)
	}
}

func TestMinimasDaBIOSMemoria(t *testing.T) { testarMinimas(t, NewMemory()) }

func TestMinimasDaBIOSPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarMinimas(t, NewPostgres(pool))
}

// docs/bios-senha.md, seção 13: a senha que vem do registro de antes entra já em uso, e nunca por cima de outra.
func testarHeranca(t *testing.T, st interface {
	SaveInventory(ctx context.Context, machineID string, r protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	InheritBIOSPassword(ctx context.Context, b BIOSPassword) (BIOSPassword, bool, error)
	CreateBIOSPassword(ctx context.Context, b BIOSPassword) (BIOSPassword, bool, error)
	BIOSPasswords(ctx context.Context, machineID string) ([]BIOSPassword, error)
}) {
	ctx, hora := t.Context(), time.Date(2026, 12, 29, 3, 0, 0, 0, time.UTC)
	for _, id := range []string{"h-1", "h-2", "h-3"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + id, OS: protocol.OSInfo{Hostname: id}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.RetireMachine(ctx, "h-3", "teste", "ana"); err != nil {
		t.Fatal(err)
	}
	b := BIOSPassword{MachineID: "h-1", Escrow: []byte("envelope"), EscrowKeyID: "0123456789ab", CreatedAt: hora, CreatedBy: "ana", Result: "veio do registro de antes"}
	g, ok, err := st.InheritBIOSPassword(ctx, b)
	if err != nil || !ok || g.ID == 0 || g.State != BIOSActive {
		t.Fatalf("%+v %v %v", g, ok, err)
	}
	if _, ok, err = st.InheritBIOSPassword(ctx, b); err != nil || ok {
		t.Errorf("por cima da que está em uso: %v %v", ok, err)
	}
	if l, _ := st.BIOSPasswords(ctx, "h-1"); len(l) != 1 || string(l[0].Escrow) != "envelope" || l[0].Result != b.Result || l[0].CreatedBy != "ana" {
		t.Errorf("%+v", l)
	}
	// Uma pendente também segura: ela pode estar a caminho da placa.
	b.MachineID = "h-2"
	if _, _, err := st.CreateBIOSPassword(ctx, b); err != nil {
		t.Fatal(err)
	}
	if _, ok, err = st.InheritBIOSPassword(ctx, b); err != nil || ok {
		t.Errorf("por cima de uma pendente: %v %v", ok, err)
	}
	for _, id := range []string{"h-3", "nunca-existiu"} {
		b.MachineID = id
		if _, _, err = st.InheritBIOSPassword(ctx, b); !errors.Is(err, ErrNoMachine) {
			t.Errorf("%s: %v", id, err)
		}
	}
}

func TestHerancaDaSenhaDaBIOSMemoria(t *testing.T) { testarHeranca(t, NewMemory()) }

func TestHerancaDaSenhaDaBIOSPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarHeranca(t, NewPostgres(pool))
}
