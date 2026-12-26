package alerts

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// A campanha que repete e não executou na data avisa uma vez, com o motivo e a próxima data.
func TestAvisoDaCampanhaQueNaoExecutou(t *testing.T) {
	ctx := t.Context()
	st, cx := store.NewMemory(), &caixa{}
	agora := time.Now().UTC()
	w := &Watcher{Store: st, Mail: cx, PublicURL: "https://patchd.exemplo:8443/", Now: func() time.Time { return agora }}
	if _, err := st.SaveInventory(ctx, "m1", protocol.InventoryReport{SchemaVersion: 1, Hash: "m1"}); err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateLocatedCampaign(ctx, campaign.Campaign{Name: "todo domingo", Type: "rescan", TTL: time.Hour, CreatedBy: "ana.souza",
		Scope: &campaign.Scope{Unlocated: true, Stages: []campaign.Stage{{Label: "Todos", Machines: 1}}}}, []campaign.Target{{MachineID: "m1", Via: campaign.ViaUnlocated}})
	if err != nil {
		t.Fatal(err)
	}
	due := agora.Add(-time.Minute).Truncate(time.Minute)
	rep := campaign.Repeat{OriginID: id, Kind: campaign.RepeatWeekly, Days: 1 << 6, Start: 22 * time.Hour, Location: time.UTC, NextAt: due, SetBy: "ana.souza", SetAt: agora}
	if err := st.SetCampaignRepeat(ctx, rep); err != nil {
		t.Fatal(err)
	}
	if n, err := w.Step(ctx); n != 0 || err != nil {
		t.Fatalf("sem nada a dizer: %d %v %v", n, err, cx.msgs)
	}
	if ok, err := st.SkipCampaignRepeat(ctx, id, due, due.AddDate(0, 0, 7), agora, "o servidor estava fora do ar na hora marcada"); !ok || err != nil {
		t.Fatal(ok, err)
	}
	for range 2 { // a segunda passada não repete o aviso
		if _, err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
	}
	m := cx.achar("Campanha que repete não executou: todo domingo\n")
	if len(m) != 1 || !strings.Contains(m[0], "toda semana (dom), às 22:00") || !strings.Contains(m[0], "fora do ar") || !strings.Contains(m[0], "/painel/campanhas/1#repetir") || !strings.Contains(m[0], "ana.souza") {
		t.Errorf("aviso:\n%s", strings.Join(cx.msgs, "\n----\n"))
	}
}
