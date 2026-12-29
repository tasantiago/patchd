package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/biosauto"
	"github.com/tasantiago/patchd/internal/protocol"
)

func testarParadasDaBIOS(t *testing.T, st interface {
	BIOSHolds(ctx context.Context, kind string) ([]biosauto.Hold, error)
	HoldBIOSAuto(ctx context.Context, kind string, s biosauto.Stop, at time.Time) (bool, error)
	ResumeBIOSAuto(ctx context.Context, kind, scope, by string, at time.Time) (bool, error)
}) {
	ctx, hora := t.Context(), time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	quer := func(ok bool, err error, esperado bool, o string) {
		t.Helper()
		if err != nil || ok != esperado {
			t.Fatalf("%s: %v %v", o, ok, err)
		}
	}
	ok, err := st.ResumeBIOSAuto(ctx, BIOSAutoPassword, "", "ana", hora)
	quer(ok, err, false, "soltar o que não parou")
	ok, err = st.HoldBIOSAuto(ctx, BIOSAutoPassword, biosauto.Stop{Reason: "3 de 9"}, hora)
	quer(ok, err, true, "parar")
	ok, err = st.HoldBIOSAuto(ctx, BIOSAutoPassword, biosauto.Stop{Reason: "outra"}, hora.Add(time.Hour))
	quer(ok, err, false, "parar de novo")
	ok, err = st.HoldBIOSAuto(ctx, BIOSAutoStandard, biosauto.Stop{Scope: "HP ProDesk 600 G5", Reason: "x"}, hora)
	quer(ok, err, true, "o padrão tem as dele")
	l, err := st.BIOSHolds(ctx, BIOSAutoPassword)
	if err != nil || len(l) != 1 || l[0].Reason != "3 de 9" || !l[0].HeldAt.Equal(hora) || !l[0].On() {
		t.Fatalf("%+v %v", l, err)
	}
	ok, err = st.ResumeBIOSAuto(ctx, BIOSAutoPassword, "", "ana", hora.Add(2*time.Hour))
	quer(ok, err, true, "soltar")
	ok, err = st.ResumeBIOSAuto(ctx, BIOSAutoPassword, "", "rui", hora.Add(3*time.Hour))
	quer(ok, err, false, "soltar duas vezes")
	if l, _ = st.BIOSHolds(ctx, BIOSAutoPassword); len(l) != 1 || l[0].On() || l[0].ResumedBy != "ana" {
		t.Fatalf("%+v", l)
	}
	ok, err = st.HoldBIOSAuto(ctx, BIOSAutoPassword, biosauto.Stop{Reason: "de novo"}, hora.Add(4*time.Hour))
	quer(ok, err, true, "parar depois de solta")
	if l, _ = st.BIOSHolds(ctx, BIOSAutoPassword); !l[0].On() || l[0].Reason != "de novo" {
		t.Fatalf("%+v", l)
	}
}

func TestParadasDaBIOSMemoria(t *testing.T) { testarParadasDaBIOS(t, NewMemory()) }

func TestParadasDaBIOSPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarParadasDaBIOS(t, NewPostgres(pool))
}

func testarMudancasPor(t *testing.T, st interface {
	SaveInventory(context.Context, string, protocol.InventoryReport) (bool, error)
	NextJobID(context.Context) (int64, error)
	CreateJob(context.Context, NewJob) error
	FinishJob(context.Context, int64, string, string, time.Time) (bool, error)
	BIOSSettingsBy(context.Context, string, time.Time) ([]JobRow, error)
}) {
	ctx, agora := t.Context(), time.Now().UTC().Truncate(time.Second)
	if _, err := st.SaveInventory(ctx, "pc-01", protocol.InventoryReport{SchemaVersion: 1, Hash: "x"}); err != nil {
		t.Fatal(err)
	}
	pede := func(tipo, quem string) int64 {
		t.Helper()
		id, err := st.NextJobID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: "pc-01", Type: tipo, CreatedBy: quem, NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: "{}", Signature: "x"}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	um := pede("bios_settings", "auto")
	pede("bios_settings", "ana")
	pede("scan", "auto")
	dois := pede("bios_settings", "auto")
	if ok, err := st.FinishJob(ctx, um, "concluido", "ok", agora); err != nil || !ok {
		t.Fatal(ok, err)
	}
	l, err := st.BIOSSettingsBy(ctx, "auto", agora.Add(-time.Hour))
	if err != nil || len(l) != 2 || l[0].ID != um || l[0].State != "concluido" || l[0].FinishedAt == nil || !l[0].FinishedAt.Equal(agora) || l[1].ID != dois || l[1].State != "pendente" || l[1].MachineID != "pc-01" {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err := st.BIOSSettingsBy(ctx, "auto", agora.Add(time.Hour)); err != nil || len(l) != 0 {
		t.Errorf("antes da data não conta: %+v %v", l, err)
	}
}

func TestMudancasPorMemoria(t *testing.T) { testarMudancasPor(t, NewMemory()) }

func TestMudancasPorPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarMudancasPor(t, NewPostgres(pool))
}
