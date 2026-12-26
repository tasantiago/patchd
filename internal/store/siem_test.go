package store

import (
	"context"
	"testing"
	"time"
)

type contratoSIEM interface {
	RecordAudit(ctx context.Context, e AuditEvent) error
	RecordSecurity(ctx context.Context, e SecurityEvent) error
	AuditEventsAfter(ctx context.Context, id int64, limit int) ([]AuditEvent, error)
	SecurityEventsAfter(ctx context.Context, id int64, limit int) ([]SecurityEvent, error)
	SIEMState(ctx context.Context) (SIEMState, bool, error)
	StartSIEM(ctx context.Context) error
	SaveSIEM(ctx context.Context, s SIEMState) error
	StopSIEM(ctx context.Context) error
	PruneSecurity(ctx context.Context, sent int64, now time.Time) error
}

func TestSIEMMemoria(t *testing.T) { testeSIEM(t, NewMemory(), func(time.Duration) {}) }

func TestSIEMPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testeSIEM(t, NewPostgres(pool), func(d time.Duration) {
		if _, err := pool.Exec(t.Context(), `UPDATE security_events SET recorded_at = recorded_at - $1::interval`, d); err != nil {
			t.Fatal(err)
		}
	})
}

func testeSIEM(t *testing.T, st contratoSIEM, envelhece func(time.Duration)) {
	ctx, agora := t.Context(), time.Now().UTC().Truncate(time.Microsecond)
	ok := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, on, err := st.SIEMState(ctx); on || err != nil {
		t.Fatal(on, err)
	}
	ok(st.SaveSIEM(ctx, SIEMState{AuditID: 9})) // desligado: nada a guardar
	ok(st.RecordAudit(ctx, AuditEvent{At: agora, Username: "ana", Action: "login.ok"}))
	ok(st.RecordSecurity(ctx, SecurityEvent{At: agora, Action: "a"}))
	ok(st.StartSIEM(ctx))
	ok(st.StartSIEM(ctx))
	antes, _ := st.AuditEventsAfter(ctx, 0, 10) // o banco pula números
	s, on, err := st.SIEMState(ctx)
	if !on || err != nil || len(antes) != 1 || s.AuditID != antes[0].ID || s.SecurityID != 1 || s.Sent != 0 || s.SentAt != nil {
		t.Fatalf("%+v %v %v", s, on, err)
	}
	for _, a := range []string{"um", "dois", "três"} {
		ok(st.RecordAudit(ctx, AuditEvent{At: agora, Username: "ana", Action: a}))
		ok(st.RecordSecurity(ctx, SecurityEvent{At: agora, Action: a, MachineID: "m", Target: "PC\x00", Detail: "d", Remote: "192.0.2.1", RequestID: "r"}))
	}
	envelhece(siemLag + time.Second) // no banco, o recém-gravado espera
	l, err := st.AuditEventsAfter(ctx, s.AuditID, 2)
	if err != nil || len(l) != 2 || l[0].Action != "um" || l[1].Action != "dois" || l[1].Hash == "" || l[1].PrevHash != l[0].Hash {
		t.Errorf("trilha: %+v %v", l, err)
	}
	e, err := st.SecurityEventsAfter(ctx, s.SecurityID, 2)
	if err != nil || len(e) != 2 || e[0].Action != "um" || e[0].Target != "PC�" || !e[0].At.Equal(agora) || e[0].MachineID != "m" || e[0].Detail != "d" || e[0].Remote != "192.0.2.1" || e[0].RequestID != "r" {
		t.Fatalf("eventos: %+v %v", e, err)
	}
	quer := SIEMState{AuditID: l[1].ID, SecurityID: e[1].ID, Sent: 4, SentAt: &agora, Failing: &agora, Problem: "não respondeu"}
	ok(st.SaveSIEM(ctx, quer))
	if s, _, err = st.SIEMState(ctx); err != nil || s.AuditID != quer.AuditID || s.SecurityID != quer.SecurityID || s.Sent != 4 || !s.SentAt.Equal(agora) || !s.Failing.Equal(agora) || s.Problem != quer.Problem {
		t.Errorf("%+v %v", s, err)
	}
	// Só sai o que já foi, e o que esperou demais.
	ok(st.PruneSecurity(ctx, s.SecurityID, agora.Add(2*time.Hour)))
	if e, err = st.SecurityEventsAfter(ctx, 0, 10); err != nil || len(e) != 1 || e[0].Action != "três" {
		t.Errorf("depois da limpeza: %+v %v", e, err)
	}
	ok(st.PruneSecurity(ctx, 0, agora.Add(keepSecurityEvents+time.Hour)))
	if e, _ = st.SecurityEventsAfter(ctx, 0, 10); len(e) != 0 {
		t.Errorf("esperou demais, e ficou: %+v", e)
	}
	ok(st.RecordSecurity(ctx, SecurityEvent{At: agora, Action: "ficou"}))
	envelhece(siemLag + time.Second)
	ok(st.StopSIEM(ctx))
	if _, on, _ = st.SIEMState(ctx); on {
		t.Error("desligado")
	}
	if e, _ = st.SecurityEventsAfter(ctx, 0, 10); len(e) != 0 {
		t.Errorf("desligado, e a fila ficou: %+v", e)
	}
}

// O recém-gravado espera: outro, gravado ao mesmo tempo e com um número menor, pode ainda não ter aparecido.
func TestEventoRecemGravadoEspera(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	if err := st.RecordSecurity(t.Context(), SecurityEvent{At: time.Now(), Action: "a"}); err != nil {
		t.Fatal(err)
	}
	if e, err := st.SecurityEventsAfter(t.Context(), 0, 10); err != nil || len(e) != 0 {
		t.Errorf("%+v %v", e, err)
	}
}
