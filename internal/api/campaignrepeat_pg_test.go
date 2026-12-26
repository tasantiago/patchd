package api_test

import (
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/window"
)

// A repetição no PostgreSQL: o escopo, o horário fixo e a data voltam do banco, a execução pausada pelo servidor dá lugar à
// nova, e duas passadas na mesma data criam uma campanha só.
func TestExecucaoDaRepeticaoPostgres(t *testing.T) {
	st := postgresDeTeste(t)
	ctx := t.Context()
	for _, id := range []string{"m1", "m2"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	sc := campaign.Scope{Unlocated: true, Stages: []campaign.Stage{{Label: "Todos", Machines: 1}}}
	id, err := st.CreateLocatedCampaign(ctx, campaign.Campaign{Name: "noite", Type: campaign.TypeOSAll, TTL: 24 * time.Hour, CreatedBy: "ana.souza", Scope: &sc, AutoResend: 2, Wake: true,
		Daily: &window.Window{Days: window.AllDays, Start: 2 * time.Hour, Duration: 3 * time.Hour, Location: time.UTC}}, []campaign.Target{{MachineID: "m1", Via: campaign.ViaUnlocated}})
	if err != nil {
		t.Fatal(err)
	}
	c, _, err := st.Campaign(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	c.State, c.Detail = campaign.StatePaused, "Todos: 1 job(s) sem sucesso"
	if ok, err := st.SaveCampaign(ctx, c, campaign.StateRunning); !ok || err != nil {
		t.Fatal(ok, err)
	}
	r := campaign.Repeat{OriginID: id, Kind: campaign.RepeatWeekly, Days: 1, Start: 8 * time.Hour, Location: time.UTC, SetBy: "ana.souza", SetAt: time.Now()}
	r.NextAt = r.Next(time.Now())
	if err := st.SetCampaignRepeat(ctx, r); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := api.RunRepeats(ctx, st, slog.New(slog.DiscardHandler), r.NextAt.Add(time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	l, err := st.Campaigns(ctx, 10)
	if err != nil || len(l) != 2 {
		t.Fatalf("campanhas: %d %v", len(l), err)
	}
	if n := l[0]; n.OriginID != id || n.State != campaign.StateRunning || n.LaunchedIdx != -1 || n.Scope.Stages[0].Machines != 2 || n.AutoResend != 2 || !n.Wake || n.Daily.String() != c.Daily.String() {
		t.Errorf("a nova: %+v", n)
	}
	if a := l[1]; a.State != campaign.StateCanceled || a.ArchivedAt == nil || a.Detail != "encerrada pela repetição; estava pausada: Todos: 1 job(s) sem sucesso" {
		t.Errorf("a anterior: %+v", a)
	}
	if ts, err := st.CampaignTargets(ctx, l[0].ID, -1); err != nil || len(ts) != 2 {
		t.Errorf("alvos: %+v %v", ts, err)
	}
}
