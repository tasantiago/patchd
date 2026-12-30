package store

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func testarContaDeSuporteMexida(t *testing.T, st interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	CheckInAll(ctx context.Context, id string, c Checkin) (bool, error)
	OpenSupportIncident(ctx context.Context, i SupportIncident) (bool, error)
	UpdateSupportIncident(ctx context.Context, i SupportIncident) error
	SupportIncidents(ctx context.Context, f SupportIncidentFilter) ([]SupportIncident, error)
	SupportUnwatched(ctx context.Context, account string) ([]string, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}) {
	ctx, hora := t.Context(), time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	caps := []string{protocol.CapabilitySupportWatch}
	for _, id := range []string{"sup-a", "sup-b", "sup-c", "sup-d"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{Family: "linux"}}); err != nil {
			t.Fatal(err)
		}
	}
	for id, s := range map[string]*protocol.SupportAccess{"sup-a": {Account: "suporte"}, "sup-b": nil, "sup-c": {Account: "root"}} {
		if _, err := st.CheckInAll(ctx, id, Checkin{Capabilities: caps, At: hora, State: &protocol.MachineState{CollectedAt: hora, Support: s}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.CheckInAll(ctx, "sup-d", Checkin{At: hora}); err != nil { // o agente anterior
		t.Fatal(err)
	}
	if l, err := st.SupportUnwatched(ctx, "suporte"); err != nil || !slices.Equal(l, []string{"sup-b", "sup-c"}) {
		t.Errorf("sem conferência: %v %v", l, err)
	}
	conta := func(f SupportIncidentFilter, quer int) []SupportIncident {
		t.Helper()
		l, err := st.SupportIncidents(ctx, f)
		if err != nil || len(l) != quer {
			t.Fatalf("%+v: %+v %v, quero %d", f, l, err, quer)
		}
		return l
	}
	abre := func(id string, at time.Time, quer bool) {
		t.Helper()
		if ok, err := st.OpenSupportIncident(ctx, SupportIncident{MachineID: id, Account: "suporte", Problems: []string{protocol.SupportPassword, protocol.SupportNoSudo}, At: at}); ok != quer || err != nil {
			t.Fatalf("%s: %v %v", id, ok, err)
		}
	}
	abre("sup-a", hora, true)
	abre("sup-a", hora.Add(time.Minute), false) // uma aberta por computador
	i := conta(SupportIncidentFilter{MachineID: "sup-a", Open: true}, 1)[0]
	if i.Account != "suporte" || len(i.Problems) != 2 || !i.At.Equal(hora) || i.ClosedAt != nil || i.TriedAt != nil {
		t.Errorf("%+v", i)
	}
	depois := hora.Add(time.Hour)
	i.Problems, i.Tries, i.TriedAt, i.Failure, i.Held = []string{protocol.SupportGone}, 2, &depois, "não deu\x00", true
	if err := st.UpdateSupportIncident(ctx, i); err != nil {
		t.Fatal(err)
	}
	if x := conta(SupportIncidentFilter{MachineID: "sup-a"}, 1)[0]; x.Tries != 2 || !x.TriedAt.Equal(depois) || !strings.HasPrefix(x.Failure, "não deu") || !x.Held || !slices.Equal(x.Problems, []string{protocol.SupportGone}) {
		t.Errorf("%+v", x)
	}
	i.ClosedAt, i.Fixed = &depois, true
	if err := st.UpdateSupportIncident(ctx, i); err != nil {
		t.Fatal(err)
	}
	i.Tries = 9 // a fechada não muda mais
	if err := st.UpdateSupportIncident(ctx, i); err != nil {
		t.Fatal(err)
	}
	if x := conta(SupportIncidentFilter{MachineID: "sup-a"}, 1)[0]; x.Tries != 2 || !x.Fixed || !x.ClosedAt.Equal(depois) {
		t.Errorf("%+v", x)
	}
	abre("sup-a", depois.Add(time.Hour), true)
	abre("sup-b", depois.Add(2*time.Hour), true)
	if l := conta(SupportIncidentFilter{Open: true}, 2); l[0].MachineID != "sup-b" {
		t.Errorf("a ordem: %+v", l)
	}
	conta(SupportIncidentFilter{Since: depois}, 2)
	conta(SupportIncidentFilter{Limit: 1}, 1)

	// Na mescla, o histórico vai junto, e cada computador continua com uma aberta só.
	if err := st.MergeMachines(ctx, "sup-a", "sup-b", "reinstalado", AuditEvent{At: depois.Add(3 * time.Hour), Username: "ana"}); err != nil {
		t.Fatal(err)
	}
	conta(SupportIncidentFilter{MachineID: "sup-b"}, 3)
	conta(SupportIncidentFilter{MachineID: "sup-b", Open: true}, 1)
	if _, err := st.RetireMachine(ctx, "sup-b", "teste", "ana"); err != nil {
		t.Fatal(err)
	}
	conta(SupportIncidentFilter{}, 0)
	conta(SupportIncidentFilter{MachineID: "sup-b"}, 3)
}

func TestContaDeSuporteMexidaMemoria(t *testing.T) { testarContaDeSuporteMexida(t, NewMemory()) }

func TestContaDeSuporteMexidaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarContaDeSuporteMexida(t, NewPostgres(pool))
}
