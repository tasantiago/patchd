package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoDiagnostico interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	SaveDiagnosis(ctx context.Context, d MachineDiagnosis) error
	Diagnostics(ctx context.Context, machineID string) ([]MachineDiagnosis, error)
}

// Os últimos diagnósticos de cada máquina, do mais novo para o mais antigo; o mesmo job duas
// vezes fica com o primeiro; texto que o banco recusaria (NUL) não perde o retrato.
func testarDiagnosticos(t *testing.T, st contratoDiagnostico) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for _, m := range []string{"diag-a", "diag-b"} {
		if _, err := st.SaveInventory(ctx, m, protocol.InventoryReport{SchemaVersion: 1, Hash: m}); err != nil {
			t.Fatal(err)
		}
	}
	job := func(m string) int64 {
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: m, Type: "diagnostico", CreatedBy: "ana", NotAfter: agora.Add(time.Hour),
			Signed: protocol.SignedJob{Payload: `{"id":` + itoa(id) + `}`, Signature: "sig"}}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	salva := func(m string, id int64, at time.Time, erro string) {
		t.Helper()
		if err := st.SaveDiagnosis(ctx, MachineDiagnosis{JobID: id, MachineID: m, By: "ana", ReceivedAt: at,
			Data: protocol.Diagnosis{CollectedAt: at, Errors: []string{erro}}}); err != nil {
			t.Fatal(err)
		}
	}
	outro := job("diag-b")
	salva("diag-b", outro, agora, "x\x00y")
	var ids []int64
	for i := range KeepDiagnostics + 3 {
		id := job("diag-a")
		ids = append(ids, id)
		salva("diag-a", id, agora.Add(time.Duration(i)*time.Minute), "primeiro")
	}
	ultimo := ids[len(ids)-1]
	salva("diag-a", ultimo, agora.Add(time.Hour), "repetido")
	l, err := st.Diagnostics(ctx, "diag-a")
	if err != nil || len(l) != KeepDiagnostics || l[0].JobID != ultimo || l[0].Data.Errors[0] != "primeiro" || l[len(l)-1].JobID != ids[3] || l[0].By != "ana" {
		t.Fatalf("lista: %d %+v %v", len(l), l, err)
	}
	if l, _ := st.Diagnostics(ctx, "diag-b"); len(l) != 1 || l[0].Data.Errors[0] != "x\uFFFDy" {
		t.Errorf("a outra máquina: %+v", l)
	}
	if l, err := st.Diagnostics(ctx, "nenhuma"); err != nil || len(l) != 0 {
		t.Errorf("sem nada: %v %v", l, err)
	}
}

func TestDiagnosticosMemoria(t *testing.T) { testarDiagnosticos(t, NewMemory()) }

func TestDiagnosticosPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarDiagnosticos(t, NewPostgres(pool))
}
