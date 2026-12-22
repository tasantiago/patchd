package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func testarAdminTemporario(t *testing.T, st interface {
	CreateTempAdmin(ctx context.Context, x TempAdmin) (int64, error)
	TempAdmins(ctx context.Context, f TempAdminFilter) ([]TempAdmin, error)
	UpdateTempAdmin(ctx context.Context, x TempAdmin, was string) (bool, error)
	MergeMachines(ctx context.Context, source, target, reason string, ev AuditEvent) error
}, registra func(string)) {
	ctx, agora := t.Context(), time.Now().UTC().Truncate(time.Second)
	registra("adm-a")
	registra("adm-b")
	ana := TempAdmin{MachineID: "adm-a", Account: `EXEMPLO\ana`, Minutes: 60, Reason: "driver\x00", TicketID: 3, GivenBy: "bia", GivenAt: agora, JobID: 9}
	id, err := st.CreateTempAdmin(ctx, ana)
	if err != nil {
		t.Fatal(err)
	}
	ana.Account = `exemplo\ANA`
	if _, err := st.CreateTempAdmin(ctx, ana); !errors.Is(err, ErrTempAdminOpen) {
		t.Errorf("duas vezes: %v", err)
	}
	ana.MachineID = "adm-b"
	if _, err := st.CreateTempAdmin(ctx, ana); err != nil {
		t.Errorf("noutro computador pode: %v", err)
	}
	lista := func(f TempAdminFilter) []TempAdmin {
		t.Helper()
		l, err := st.TempAdmins(ctx, f)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	l := lista(TempAdminFilter{MachineID: "adm-a", Open: true})
	if len(l) != 1 || l[0].ID != id || l[0].State != TempAdminSent || l[0].TicketID != 3 || l[0].Reason != "driver\ufffd" || !l[0].GivenAt.Equal(agora) || l[0].Until != nil {
		t.Fatalf("%+v", l)
	}
	x, ate := l[0], agora.Add(time.Hour)
	x.State, x.Since, x.Until = TempAdminActive, &agora, &ate
	if ok, err := st.UpdateTempAdmin(ctx, x, TempAdminSent); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, _ := st.UpdateTempAdmin(ctx, x, TempAdminSent); ok {
		t.Error("a situação já tinha mudado")
	}
	if l := lista(TempAdminFilter{Open: true}); len(l) != 2 || l[1].Until == nil || !l[1].Until.Equal(ate) {
		t.Errorf("do parque: %+v", l)
	}
	if l := lista(TempAdminFilter{Since: agora.Add(time.Minute)}); len(l) != 0 {
		t.Errorf("desde depois: %d", len(l))
	}
	if err := st.MergeMachines(ctx, "adm-a", "adm-b", "o mesmo equipamento", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	l = lista(TempAdminFilter{MachineID: "adm-b"})
	if len(l) != 2 || l[1].State != TempAdminEnded || l[1].EndedAt == nil || l[0].State != TempAdminSent {
		t.Errorf("a mescla: %+v", l)
	}
	if ana.Account = `EXEMPLO\nova`; len(lista(TempAdminFilter{MachineID: "adm-a"})) != 0 {
		t.Error("ficou no registro incorporado")
	}
}

func TestAdminTemporarioMemoria(t *testing.T) {
	st := NewMemory()
	testarAdminTemporario(t, st, registraMaquinas(t, st))
}

func TestAdminTemporarioPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarAdminTemporario(t, st, registraMaquinas(t, st))
}
