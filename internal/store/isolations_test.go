package store

import (
	"context"
	"testing"
	"time"
)

type contratoIsolamento interface {
	SaveIsolation(ctx context.Context, i Isolation) (int64, bool, error)
	ReportIsolation(ctx context.Context, machineID string, r *IsolationReport, at time.Time) error
	ReleaseIsolation(ctx context.Context, machineID, by string, at time.Time) (bool, error)
	EndIsolation(ctx context.Context, machineID string, jobID int64, how, detail string, unseen bool, at time.Time) (bool, error)
	Isolations(ctx context.Context, f IsolationFilter) ([]Isolation, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

func testarIsolamento(t *testing.T, st contratoIsolamento, registra func(id string)) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for _, id := range []string{"note-a", "note-b", "note-c", "note-d"} {
		registra(id)
	}
	pede := func(id string, job int64, prazo time.Duration) int64 {
		t.Helper()
		n, ok, err := st.SaveIsolation(ctx, Isolation{MachineID: id, Reason: "suspeita\x00", RequestedAt: agora, RequestedBy: "ana", JobID: job, Until: agora.Add(prazo)})
		if err != nil || !ok {
			t.Fatalf("pedir %s: %v %v", id, ok, err)
		}
		return n
	}
	diz := func(id string, r *IsolationReport, quando time.Duration) {
		t.Helper()
		if err := st.ReportIsolation(ctx, id, r, agora.Add(quando)); err != nil {
			t.Fatal(err)
		}
	}
	ultimo := func(id string) Isolation {
		t.Helper()
		l, err := st.Isolations(ctx, IsolationFilter{MachineID: id})
		if err != nil || len(l) == 0 {
			t.Fatalf("%s: %+v %v", id, l, err)
		}
		return l[0]
	}
	if _, ok, err := st.SaveIsolation(ctx, Isolation{MachineID: "nao-existe", RequestedAt: agora, Until: agora}); ok || err != nil {
		t.Errorf("máquina que não existe: %v %v", ok, err)
	}
	diz("note-a", nil, 0) // sem pedido: nada
	n := pede("note-a", 10, 24*time.Hour)
	diz("note-a", nil, time.Minute) // ainda não recebeu
	if i := ultimo("note-a"); i.EndedAt != nil || i.SeenAt != nil || i.Reason != "suspeita\ufffd" {
		t.Fatalf("esperando: %+v", i)
	}
	rep := &IsolationReport{JobID: 10, Since: agora, Until: agora.Add(24 * time.Hour), Proven: true}
	diz("note-a", rep, 2*time.Minute)
	diz("note-a", rep, 3*time.Minute)
	if i := ultimo("note-a"); i.ID != n || i.SeenAt == nil || !i.SeenAt.Equal(agora.Add(2*time.Minute)) || !i.Proven {
		t.Fatalf("confirmado: %+v", i)
	}
	// Prorrogar é a mesma linha; e a falha da prorrogação não encerra o que já vale.
	if m := pede("note-a", 11, 48*time.Hour); m != n {
		t.Errorf("prorrogar abriu outro: %d", m)
	}
	if ok, err := st.EndIsolation(ctx, "note-a", 11, IsolationFailed, "recusado", true, agora); ok || err != nil {
		t.Errorf("a recusa encerrou o que já valia: %v %v", ok, err)
	}
	if ok, _ := st.EndIsolation(ctx, "note-a", 10, IsolationFailed, "", false, agora); ok {
		t.Error("o resultado de um job antigo encerrou o novo")
	}
	if ok, err := st.ReleaseIsolation(ctx, "note-a", "bia", agora.Add(time.Hour)); !ok || err != nil {
		t.Fatal(ok, err)
	}
	diz("note-a", nil, 2*time.Hour)
	if i := ultimo("note-a"); i.EndedHow != IsolationReleased || i.ReleaseBy != "bia" || i.EndedAt == nil {
		t.Errorf("liberado: %+v", i)
	}
	if ok, _ := st.ReleaseIsolation(ctx, "note-a", "bia", agora); ok {
		t.Error("liberou o que já terminou")
	}
	// O prazo, o desfeito na máquina, e o que nunca chegou a ela.
	for _, c := range []struct {
		id    string
		ve    bool
		fim   time.Duration
		quero string
	}{{"note-b", true, 59 * time.Minute, IsolationExpired}, {"note-c", true, 10 * time.Minute, IsolationLocal}, {"note-d", false, 2 * time.Hour, IsolationFailed}} {
		pede(c.id, 20, time.Hour)
		if c.ve {
			diz(c.id, &IsolationReport{JobID: 20, Since: agora, Until: agora.Add(time.Hour)}, time.Minute)
		}
		diz(c.id, nil, c.fim)
		if i := ultimo(c.id); i.EndedHow != c.quero {
			t.Errorf("%s: %+v, quero %s", c.id, i, c.quero)
		}
	}
	// Isolada sem o servidor saber: aparece, para poder voltar.
	diz("note-d", &IsolationReport{JobID: 5, Since: agora, Until: agora.Add(time.Hour)}, 3*time.Hour)
	if i := ultimo("note-d"); i.EndedAt != nil || i.RequestedBy != "" || i.JobID != 5 {
		t.Errorf("desconhecido: %+v", i)
	}
	pede("note-c", 30, time.Hour)
	if l, err := st.Isolations(ctx, IsolationFilter{Open: true}); err != nil || len(l) != 2 || l[0].MachineID != "note-c" {
		t.Errorf("em curso: %+v %v", l, err)
	}
	if l, err := st.Isolations(ctx, IsolationFilter{Since: agora.Add(150 * time.Minute)}); err != nil || len(l) != 1 || l[0].MachineID != "note-d" {
		t.Errorf("mudaram: %+v %v", l, err)
	}
	// Na mescla, com os dois isolados, fica o do destino, e a história vai junto.
	if err := st.MergeMachines(ctx, "note-c", "note-d", "o mesmo equipamento", AuditEvent{Username: "ana", At: agora}); err != nil {
		t.Fatal(err)
	}
	l, err := st.Isolations(ctx, IsolationFilter{MachineID: "note-d"})
	if err != nil || len(l) != 4 || l[0].JobID != 5 || l[0].EndedAt != nil || l[1].EndedAt == nil {
		t.Errorf("mescla: %+v %v", l, err)
	}
}

func TestIsolamentoMemoria(t *testing.T) {
	st := NewMemory()
	testarIsolamento(t, st, registraMaquinas(t, st))
}

func TestIsolamentoPostgres(t *testing.T) {
	ctx := context.Background()
	pool := bancoDeTeste(t)
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarIsolamento(t, st, registraMaquinas(t, st))
	if _, err := st.Prune(ctx, Retention{History: 90 * 24 * time.Hour, Jobs: 100 * 24 * time.Hour}, time.Now().Add(200*24*time.Hour), false); err != nil {
		t.Fatal(err)
	}
	if l, err := st.Isolations(ctx, IsolationFilter{}); err != nil || len(l) != 1 || l[0].EndedAt != nil {
		t.Errorf("retenção: %+v %v", l, err)
	}
}
