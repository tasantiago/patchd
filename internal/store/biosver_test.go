package store

import (
	"context"
	"testing"
	"time"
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
