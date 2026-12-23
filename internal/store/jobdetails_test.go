package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoErros interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	NextJobID(ctx context.Context) (int64, error)
	CreateJob(ctx context.Context, j NewJob) error
	FinishJob(ctx context.Context, id int64, state, detail string, at time.Time) (bool, error)
	MachinesWithError(ctx context.Context, code string, since time.Time) (int, error)
}

// Em quantas máquinas o erro apareceu: cada uma conta uma vez, só as falhas, só o código inteiro.
func testarErros(t *testing.T, st contratoErros) {
	ctx, agora := context.Background(), time.Now().UTC()
	for _, id := range []string{"er-a", "er-b", "er-c"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	for _, j := range []struct{ maq, estado, detalhe string }{
		{"er-a", jobs.StateFailed, "o instalador terminou com o código 1603"},
		{"er-a", jobs.StateFailed, "Código de saída 1603 em 4s"},
		{"er-b", jobs.StateFailed, "exit status 1603"},
		{"er-b", jobs.StateDone, "código 1618 e depois deu certo"},
		{"er-c", jobs.StateFailed, "baixou 1603 arquivos; código 16031; busca: HRESULT 0x80244007 (o servidor recusou)"},
		{"er-c", jobs.StatePostponed, "0x80240016 WU_E_INSTALL_NOT_ALLOWED"},
	} {
		id, err := st.NextJobID(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: j.maq, Type: "rescan", Signed: protocol.SignedJob{Payload: `{"id":` + itoa(id) + `}`, Signature: "s"}, CreatedBy: "t", NotAfter: agora.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if ok, err := st.FinishJob(ctx, id, j.estado, j.detalhe, agora); !ok || err != nil {
			t.Fatalf("%+v: %v %v", j, ok, err)
		}
	}
	for codigo, quer := range map[string]int{"1603": 2, "1618": 0, "0x80244007": 1, "0X80244007": 1, "0x80240016": 1, "0x8024400": 0, "0x80070005": 0, "ERR_A(": 0} {
		if n, err := st.MachinesWithError(ctx, codigo, agora.Add(-time.Hour)); err != nil || n != quer {
			t.Errorf("%s: %d (%v), quero %d", codigo, n, err, quer)
		}
	}
	if n, _ := st.MachinesWithError(ctx, "1603", agora.Add(time.Hour)); n != 0 {
		t.Errorf("fora do prazo: %d", n)
	}
}

func TestErrosMemoria(t *testing.T) { testarErros(t, NewMemory()) }

func TestErrosPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarErros(t, NewPostgres(pool))
}
