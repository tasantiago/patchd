package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoPostura interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	Posture(ctx context.Context, machineID string) (MachinePosture, bool, error)
	Postures(ctx context.Context) ([]MachinePosture, error)
	SavePosture(ctx context.Context, m MachinePosture, events []PostureEvent) error
	TouchPosture(ctx context.Context, machineID string, at time.Time) error
	PostureEvents(ctx context.Context, f PostureEventFilter) ([]PostureEvent, error)
}

// A postura: gravar, trocar, confirmar; as mudanças da mais nova para a mais antiga, com os
// filtros; a aposentada sai do parque, mas o histórico dela continua na página dela.
func testarPostura(t *testing.T, st contratoPostura) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	for _, m := range []string{"seg-a", "seg-b"} {
		if _, err := st.SaveInventory(ctx, m, protocol.InventoryReport{SchemaVersion: 1, Hash: m}); err != nil {
			t.Fatal(err)
		}
	}
	if _, ok, err := st.Posture(ctx, "seg-a"); ok || err != nil {
		t.Fatal("vazio", ok, err)
	}
	on := true
	a := MachinePosture{MachineID: "seg-a", ChangedAt: agora, SeenAt: agora, Known: map[string]posture.Known{"smb1": {Level: posture.Bad}, "administradores": {Level: posture.Warn, Names: []string{`X\ana`}}},
		Data: protocol.Posture{OS: "windows", CollectedAt: agora, SMB1: &on, NoPassword: []string{"nul\x00"}}}
	if err := st.SavePosture(ctx, a, nil); err != nil {
		t.Fatal(err)
	}
	depois := agora.Add(time.Hour)
	a.ChangedAt, a.SeenAt = depois, depois
	if err := st.SavePosture(ctx, a, []PostureEvent{
		{At: agora.Add(-48 * time.Hour), Check: "uac", From: posture.OK, To: posture.Bad, Worse: true, Detail: "desligado"},
		{At: depois, Check: "firewall", From: posture.Bad, To: posture.OK}}); err != nil {
		t.Fatal(err)
	}
	b := MachinePosture{MachineID: "seg-b", ChangedAt: agora, SeenAt: agora, Known: map[string]posture.Known{}, Data: protocol.Posture{OS: "linux"}}
	if err := st.SavePosture(ctx, b, []PostureEvent{{At: depois, Check: "cifra", From: posture.OK, To: posture.Warn, Worse: true}}); err != nil {
		t.Fatal(err)
	}
	if err := st.TouchPosture(ctx, "seg-a", depois.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.Posture(ctx, "seg-a")
	if err != nil || !ok || !got.ChangedAt.Equal(depois) || !got.SeenAt.Equal(depois.Add(time.Hour)) || !*got.Data.SMB1 || got.Data.NoPassword[0] != "nul\uFFFD" ||
		got.Known["administradores"].Names[0] != `X\ana` {
		t.Errorf("%+v %v", got, err)
	}
	if l, _ := st.Postures(ctx); len(l) != 2 || l[0].MachineID != "seg-a" {
		t.Errorf("parque: %+v", l)
	}
	if l, _ := st.PostureEvents(ctx, PostureEventFilter{MachineID: "seg-a"}); len(l) != 2 || l[0].Check != "firewall" || l[1].Detail != "desligado" || l[1].To != posture.Bad {
		t.Errorf("da máquina: %+v", l)
	}
	if l, _ := st.PostureEvents(ctx, PostureEventFilter{Worse: true, Since: agora.Add(-time.Hour)}); len(l) != 1 || l[0].MachineID != "seg-b" {
		t.Errorf("pioraram: %+v", l)
	}
	if l, _ := st.PostureEvents(ctx, PostureEventFilter{Limit: 1}); len(l) != 1 {
		t.Errorf("limite: %+v", l)
	}
	if ok, err := st.RetireMachine(ctx, "seg-b", "aposentada no teste", "ana"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	if l, _ := st.Postures(ctx); len(l) != 1 {
		t.Errorf("sem a aposentada: %+v", l)
	}
	if l, _ := st.PostureEvents(ctx, PostureEventFilter{}); len(l) != 2 {
		t.Errorf("eventos sem a aposentada: %+v", l)
	}
	if l, _ := st.PostureEvents(ctx, PostureEventFilter{MachineID: "seg-b"}); len(l) != 1 {
		t.Errorf("histórico da aposentada: %+v", l)
	}
}

func TestPosturaMemoria(t *testing.T) { testarPostura(t, NewMemory()) }

func TestPosturaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarPostura(t, NewPostgres(pool))
}
