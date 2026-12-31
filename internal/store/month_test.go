package store

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoMes interface {
	SaveInventory(ctx context.Context, id string, r protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	FinishJob(ctx context.Context, id int64, state, detail string, at time.Time) (bool, error)
	JobTallies(ctx context.Context, from, to time.Time) ([]JobTally, error)
	JobsEnded(ctx context.Context, states []string, from, to time.Time) ([]JobRow, error)
	DeliverJobs(ctx context.Context, machineID string, now time.Time) ([]protocol.SignedJob, error)
	MachinesRestarting(ctx context.Context, since time.Time) ([]string, error)
	MachinesDone(ctx context.Context, types []string, from, to time.Time) (int, error)
	FleetMoves(ctx context.Context, from, to time.Time) (in, out int, first time.Time, err error)
}

func testarMes(t *testing.T, st contratoMes) {
	ctx := t.Context()
	agora := time.Now().UTC().Truncate(time.Second)
	if in, out, first, err := st.FleetMoves(ctx, agora, agora); in != 0 || out != 0 || !first.IsZero() || err != nil {
		t.Fatalf("vazio: %d %d %v %v", in, out, first, err)
	}
	for _, id := range []string{"me-1", "me-2", "me-3"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "sha256:" + id, OS: protocol.OSInfo{Hostname: id}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.RetireMachine(ctx, "me-3", "teste", "ana"); err != nil {
		t.Fatal(err)
	}
	de, ate := agora.Add(-time.Hour), agora.Add(time.Hour)
	for _, j := range []struct {
		maquina, tipo, autor, estado string
		fim                          time.Time
	}{
		{"me-1", "update", "ana", "concluido", de},                                // no primeiro instante: conta
		{"me-1", "update", "ana", "concluido", ate},                               // no instante em que o próximo começa: não
		{"me-1", "update", "ana", "concluido", agora},                             //
		{"me-2", "thirdparty", "ana", "falhou", agora},                            //
		{"me-2", "correcao", SelfServiceAuthorPrefix + "rui", "concluido", agora}, // pela Central
		{"me-2", "update", "ana", "", agora},                                      // ainda na fila
	} {
		id, err := st.NextJobID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: j.maquina, Type: j.tipo, CreatedBy: j.autor, NotAfter: ate}); err != nil {
			t.Fatal(err)
		}
		if j.estado == "" {
			continue
		}
		if ok, err := st.FinishJob(ctx, id, j.estado, "", j.fim); !ok || err != nil {
			t.Fatal(ok, err)
		}
	}
	got, err := st.JobTallies(ctx, de, ate)
	if want := []JobTally{{"correcao", "concluido", true, 1}, {"thirdparty", "falhou", false, 1}, {"update", "concluido", false, 2}}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("%+v %v", got, err)
	}
	if l, err := st.JobsEnded(ctx, []string{"falhou", "recusado"}, de, ate); err != nil || len(l) != 1 || l[0].MachineID != "me-2" || l[0].Type != "thirdparty" || !l[0].FinishedAt.Equal(agora) {
		t.Errorf("os que falharam: %+v %v", l, err)
	}
	if l, err := st.JobsEnded(ctx, []string{"concluido"}, de, ate); err != nil || len(l) != 3 || !l[2].FinishedAt.Equal(de) { // o do último instante é do mês seguinte
		t.Errorf("os concluídos: %+v %v", l, err)
	}
	if n, err := st.MachinesDone(ctx, []string{"update", "thirdparty"}, de, ate); n != 1 || err != nil {
		t.Errorf("computadores: %d %v", n, err)
	}
	if in, out, first, err := st.FleetMoves(ctx, de, ate); in != 3 || out != 1 || first.Before(de) || first.After(ate) || err != nil {
		t.Errorf("entraram e saíram: %d %d %v %v", in, out, first, err)
	}
	if in, out, _, _ := st.FleetMoves(ctx, de.Add(-time.Hour), de); in != 0 || out != 0 {
		t.Errorf("antes: %d %d", in, out)
	}
	// Os mandados reiniciar: só os que já receberam a ordem.
	for maquina, tipo := range map[string]string{"me-1": jobs.TypeReboot, "me-2": jobs.TypeShutdown} {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: maquina, Type: tipo, CreatedBy: "ana", NotAfter: ate}); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := st.MachinesRestarting(ctx, de); len(l) != 0 || err != nil {
		t.Errorf("ainda na fila: %v %v", l, err)
	}
	for _, id := range []string{"me-1", "me-2"} {
		if _, err := st.DeliverJobs(ctx, id, agora); err != nil {
			t.Fatal(err)
		}
	}
	if l, err := st.MachinesRestarting(ctx, agora.Add(-time.Minute)); !reflect.DeepEqual(l, []string{"me-1", "me-2"}) || err != nil {
		t.Errorf("reiniciando: %v %v", l, err)
	}
	if l, err := st.MachinesRestarting(ctx, agora.Add(time.Minute)); len(l) != 0 || err != nil {
		t.Errorf("já passou: %v %v", l, err)
	}
}

func TestMesMemoria(t *testing.T) { testarMes(t, NewMemory()) }

func TestMesPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarMes(t, NewPostgres(pool))
}
