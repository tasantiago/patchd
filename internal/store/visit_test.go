package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoVisita interface {
	contratoDiagnostico
	contratoAnotacoes
	HealthReadings(ctx context.Context, since time.Time) ([]MachineHealth, error)
	PinnedNotes(ctx context.Context) ([]MachineNote, error)
}

// O hardware do diagnóstico mais novo de cada máquina, no prazo; e as anotações fixadas do parque.
func testarVisita(t *testing.T, st contratoVisita) {
	ctx, agora := context.Background(), time.Now().UTC().Truncate(time.Microsecond)
	for _, m := range []string{"vi-a", "vi-b", "vi-c"} {
		if _, err := st.SaveInventory(ctx, m, protocol.InventoryReport{SchemaVersion: 1, Hash: m}); err != nil {
			t.Fatal(err)
		}
	}
	ruim := true
	salva := func(m string, ha time.Duration, d protocol.Diagnosis) {
		t.Helper()
		id, _ := st.NextJobID(ctx)
		if err := st.CreateJob(ctx, NewJob{ID: id, MachineID: m, Type: "diagnostico", CreatedBy: "ana", NotAfter: agora.Add(time.Hour), Signed: protocol.SignedJob{Payload: `{"id":` + itoa(id) + `}`, Signature: "sig"}}); err != nil {
			t.Fatal(err)
		}
		d.CollectedAt = agora.Add(-ha)
		if err := st.SaveDiagnosis(ctx, MachineDiagnosis{JobID: id, MachineID: m, By: "ana", ReceivedAt: agora.Add(-ha), Data: d}); err != nil {
			t.Fatal(err)
		}
	}
	salva("vi-a", 48*time.Hour, protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "velho"}}})
	salva("vi-a", time.Hour, protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "novo", Failing: &ruim}}, Battery: &protocol.DiagBattery{Health: 38}, Network: &protocol.DiagNetwork{Gateway: "192.0.2.1", LinkMbps: 10, Drops: &protocol.DiagDrops{Count: 7}}})
	salva("vi-b", time.Hour, protocol.Diagnosis{Network: &protocol.DiagNetwork{Gateway: "192.0.2.1"}})
	salva("vi-c", 90*24*time.Hour, protocol.Diagnosis{DiskHealth: []protocol.DiagDisk{{Model: "antigo demais", Failing: &ruim}}})
	l, err := st.HealthReadings(ctx, agora.Add(-60*24*time.Hour))
	if err != nil || len(l) != 2 || l[0].MachineID != "vi-a" || len(l[0].Disks) != 1 || l[0].Disks[0].Model != "novo" || l[0].Disks[0].Failing == nil || l[0].Battery == nil || l[0].Battery.Health != 38 ||
		len(l[1].Disks) != 0 || l[1].Battery != nil || !l[0].ReceivedAt.Equal(agora.Add(-time.Hour)) || l[0].LinkMbps != 10 || l[0].Drops != 7 || l[1].LinkMbps != 0 || l[1].Drops != 0 {
		t.Fatalf("%+v %v", l, err)
	}

	nota := func(m, texto string, fixa bool) int64 {
		t.Helper()
		id, ok, err := st.AddMachineNote(ctx, MachineNote{MachineID: m, At: agora, By: "ana", Text: texto, Pinned: fixa})
		if err != nil || !ok {
			t.Fatal(ok, err)
		}
		return id
	}
	nota("vi-b", "solta", false)
	nota("vi-b", "primeira", true)
	nota("vi-a", "a", true)
	saiu := nota("vi-a", "retirada", true)
	nota("vi-b", "segunda", true)
	if ok, err := st.RemoveMachineNote(ctx, "vi-a", saiu, "ana", agora); !ok || err != nil {
		t.Fatal(ok, err)
	}
	n, err := st.PinnedNotes(ctx)
	if err != nil || len(n) != 3 || n[0].Text != "a" || n[1].Text != "segunda" || n[2].Text != "primeira" || n[2].MachineID != "vi-b" || n[0].By != "ana" {
		t.Errorf("%+v %v", n, err)
	}
}

func TestVisitaMemoria(t *testing.T) { testarVisita(t, NewMemory()) }

func TestVisitaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarVisita(t, NewPostgres(pool))
}
