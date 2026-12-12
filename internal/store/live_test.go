package store

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/perfeval"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoAoVivo interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	CheckIn(ctx context.Context, id, agentVersion, inventoryHash string, tls bool) (bool, error)
	SavePerf(ctx context.Context, machineID string, samples []protocol.PerfSample, policy protocol.MonitorPolicy, now time.Time) ([]perfeval.Change, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	FinishJob(ctx context.Context, id int64, state, detail string, at time.Time) (bool, error)
	LiveFleet(ctx context.Context, now time.Time, window time.Duration) (LiveFleet, error)
	LivePerfSeries(ctx context.Context, since time.Time) ([]LivePerfPoint, error)
	LivePerfLatest(ctx context.Context, since time.Time) ([]LiveLatest, error)
	LiveJobsPerHour(ctx context.Context, since time.Time) ([]LiveJobsHour, error)
	LiveJobsFinished(ctx context.Context, since time.Time, limit int) ([]JobRow, error)
}

// Os agregados dos dashboards ao vivo (D2): o parque visto há pouco, a série por minuto das
// amostras, a amostra mais recente de cada máquina e os jobs terminados por hora.
func testarAoVivo(t *testing.T, st contratoAoVivo) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Minute)
	for _, id := range []string{"viv-a", "viv-b"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: "h-" + id, CollectedAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.CheckIn(ctx, "viv-a", "v1", "", true); err != nil { // viv-a falou agora; viv-b, no inventário
		t.Fatal(err)
	}
	f, err := st.LiveFleet(ctx, time.Now().UTC(), 5*time.Minute)
	if err != nil || f.Total != 2 || f.SeenNow < 1 {
		t.Fatalf("parque: %+v %v", f, err)
	}
	pol := protocol.MonitorPolicy{CPUPct: 90, MemPct: 90, DiskFreePct: 10, Minutes: 10}
	if _, err := st.SavePerf(ctx, "viv-a", []protocol.PerfSample{
		{At: agora.Add(-2 * time.Minute), CPU: 10, Mem: 40, Disks: map[string]float64{"C:": 50, "D:": 8}},
		{At: agora.Add(-time.Minute), CPU: 30, Mem: 60, Disks: map[string]float64{"C:": 50}},
	}, pol, agora); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SavePerf(ctx, "viv-b", []protocol.PerfSample{{At: agora.Add(-time.Minute), CPU: 50, Mem: 20}}, pol, agora); err != nil {
		t.Fatal(err)
	}
	ser, err := st.LivePerfSeries(ctx, agora.Add(-time.Hour))
	if err != nil || len(ser) != 2 || ser[0].Machines != 1 || ser[1].Machines != 2 || ser[1].CPU != 40 || ser[1].Mem != 40 || !ser[1].At.Equal(agora.Add(-time.Minute)) {
		t.Fatalf("série: %+v %v", ser, err)
	}
	lat, err := st.LivePerfLatest(ctx, agora.Add(-10*time.Minute))
	if err != nil || len(lat) != 2 || lat[0].MachineID != "viv-a" || lat[0].CPU != 30 || lat[0].MinDisk != 50 || lat[1].MinDisk != -1 {
		t.Fatalf("mais recentes: %+v %v", lat, err)
	}
	if v := LiveAvg(lat, func(l LiveLatest) float64 { return l.CPU }); v != 40 {
		t.Errorf("média: %v", v)
	}
	if v := LiveAvg(nil, func(l LiveLatest) float64 { return l.CPU }); !math.IsNaN(v) {
		t.Errorf("média sem amostra: %v", v)
	}
	// Jobs: um concluído e um com falha na mesma hora; um em aberto conta como entregue/pendente.
	job := func(state string) {
		t.Helper()
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: "viv-a", Type: "rescan", CreatedBy: "t", NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: `{"id":1,"type":"rescan"}`, Signature: "s"}}); err != nil {
			t.Fatal(err)
		}
		if state != "" {
			if ok, err := st.FinishJob(ctx, id, state, "", time.Now().UTC()); err != nil || !ok {
				t.Fatalf("encerrar: %v %v", ok, err)
			}
		}
	}
	job("concluido")
	job("falhou")
	job("")
	hs, err := st.LiveJobsPerHour(ctx, agora.Add(-24*time.Hour))
	if err != nil || len(hs) != 1 || hs[0].Done != 1 || hs[0].Failed != 1 {
		t.Fatalf("jobs por hora: %+v %v", hs, err)
	}
	if f, _ := st.LiveFleet(ctx, time.Now().UTC(), time.Hour); f.JobsPending != 1 {
		t.Errorf("jobs pendentes: %+v", f)
	}
	// Os terminados, do mais recente (o que falhou, encerrado por último) para o mais velho; o
	// pendente fica fora; o limite vale.
	fin, err := st.LiveJobsFinished(ctx, agora.Add(-30*time.Minute), 10)
	if err != nil || len(fin) != 2 || fin[0].State != "falhou" || fin[1].State != "concluido" || fin[0].FinishedAt == nil {
		t.Fatalf("terminados: %+v %v", fin, err)
	}
	if fin, _ := st.LiveJobsFinished(ctx, agora.Add(-30*time.Minute), 1); len(fin) != 1 || fin[0].State != "falhou" {
		t.Errorf("terminados com limite 1: %+v", fin)
	}
	if fin, _ := st.LiveJobsFinished(ctx, time.Now().UTC().Add(time.Hour), 10); len(fin) != 0 {
		t.Errorf("terminados no futuro: %+v", fin)
	}
}

func TestAoVivoMemoria(t *testing.T) { testarAoVivo(t, NewMemory()) }

func TestAoVivoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarAoVivo(t, NewPostgres(pool))
	// B9j: o job criado há 10 dias (janela marcada para a semana seguinte) que terminou agora
	// conta na série e na lista dos terminados.
	if _, err := pool.Exec(context.Background(), `UPDATE jobs SET created_at = now() - interval '10 days' WHERE state = 'falhou'`); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	agora := time.Now().UTC()
	if hs, err := st.LiveJobsPerHour(context.Background(), agora.Add(-24*time.Hour)); err != nil || len(hs) != 1 || hs[0].Failed != 1 {
		t.Errorf("série sem o job criado há 10 dias: %+v %v", hs, err)
	}
	if fin, err := st.LiveJobsFinished(context.Background(), agora.Add(-30*time.Minute), 10); err != nil || len(fin) != 2 {
		t.Errorf("terminados sem o job criado há 10 dias: %+v %v", fin, err)
	}
}
