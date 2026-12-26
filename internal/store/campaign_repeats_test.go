package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/window"
)

type contratoRepeticao interface {
	contratoCampanhas
	CreateLocatedCampaign(ctx context.Context, c campaign.Campaign, targets []campaign.Target) (int64, error)
	CampaignTargets(ctx context.Context, id int64, idx int) ([]campaign.Target, error)
	CampaignRepeats(ctx context.Context) ([]campaign.Repeat, error)
	CampaignRepeat(ctx context.Context, origin int64) (campaign.Repeat, bool, error)
	SetCampaignRepeat(ctx context.Context, r campaign.Repeat) error
	StopCampaignRepeat(ctx context.Context, origin int64) (bool, error)
	SkipCampaignRepeat(ctx context.Context, origin int64, due, next, at time.Time, note string) (bool, error)
	CreateRepeatedCampaign(ctx context.Context, c campaign.Campaign, targets []campaign.Target, due, next time.Time) (int64, bool, error)
	LatestRun(ctx context.Context, origin int64) (campaign.Campaign, bool, error)
	CampaignRuns(ctx context.Context, origin int64, limit int) ([]campaign.Run, error)
}

func testarRepeticao(t *testing.T, st contratoRepeticao) {
	ctx := t.Context()
	for _, id := range []string{"rep-a", "rep-b"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	alvo := func(ids ...string) (out []campaign.Target) {
		for _, id := range ids {
			out = append(out, campaign.Target{MachineID: id, Via: campaign.ViaUnlocated})
		}
		return out
	}
	base := campaign.Campaign{Name: "mensal", Type: "rescan", TTL: time.Hour, CreatedBy: "ana", Scope: &campaign.Scope{Unlocated: true, Stages: []campaign.Stage{{Label: "Todos", Machines: 1}}}}
	id, err := st.CreateLocatedCampaign(ctx, base, alvo("rep-a"))
	if err != nil {
		t.Fatal(err)
	}
	due := time.Date(2027, 1, 5, 12, 0, 0, 0, time.UTC)
	pvh, err := time.LoadLocation("America/Porto_Velho")
	if err != nil {
		t.Fatal(err)
	}
	rep := campaign.Repeat{OriginID: id, Kind: campaign.RepeatWeekly, Days: 0b1000001, Start: 8*time.Hour + 30*time.Minute, Location: pvh, AllBuildings: true,
		NextAt: due, SetBy: "ana", SetAt: due.Add(-time.Hour)}
	if err := st.SetCampaignRepeat(ctx, rep); err != nil {
		t.Fatal(err)
	}
	got, ok, err := st.CampaignRepeat(ctx, id)
	if err != nil || !ok || got.Kind != rep.Kind || got.Days != window.Days(0b1000001) || got.Start != rep.Start || got.Location.String() != "America/Porto_Velho" ||
		!got.AllBuildings || !got.NextAt.Equal(due) || got.SetBy != "ana" || !got.SetAt.Equal(rep.SetAt) || got.Note != "" || got.NoteAt != nil {
		t.Fatalf("lida: %+v %t %v", got, ok, err)
	}
	semConjunto := rep
	semConjunto.OriginID = 999999
	if err := st.SetCampaignRepeat(ctx, semConjunto); !errors.Is(err, ErrNoCampaign) {
		t.Errorf("sem campanha: %v", err)
	}
	invalida := rep
	invalida.Days = 0
	if st.SetCampaignRepeat(ctx, invalida) == nil {
		t.Error("repetição sem dia gravada")
	}

	// Pular: grava o motivo e anda; com a data velha, não faz nada.
	next, at := due.AddDate(0, 0, 7), due.Add(time.Minute)
	if ok, err := st.SkipCampaignRepeat(ctx, id, due, next, at, "servidor fora do ar"); err != nil || !ok {
		t.Fatalf("pular: %t %v", ok, err)
	}
	if ok, _ := st.SkipCampaignRepeat(ctx, id, due, next, at, "outra vez"); ok {
		t.Error("a mesma data pulada duas vezes")
	}
	if got, _, _ := st.CampaignRepeat(ctx, id); got.Note != "servidor fora do ar" || got.NoteAt == nil || !got.NoteAt.Equal(at) || !got.NextAt.Equal(next) {
		t.Errorf("pulada: %+v", got)
	}

	// Executar: cria uma vez só por data, com os alvos do dia, ligada à primeira.
	nova := base.Again()
	nova.OriginID, nova.CreatedBy, nova.Scope = id, "repetição · ana", base.Scope
	depois := next.AddDate(0, 0, 7)
	id2, ok, err := st.CreateRepeatedCampaign(ctx, nova, alvo("rep-a", "rep-b"), next, depois)
	if err != nil || !ok {
		t.Fatalf("executar: %t %v", ok, err)
	}
	if n, ok, err := st.CreateRepeatedCampaign(ctx, nova, alvo("rep-a"), next, depois); ok || err != nil {
		t.Errorf("a mesma data criou outra: %d %v", n, err)
	}
	if got, _, _ := st.CampaignRepeat(ctx, id); got.Note != "" || got.NoteAt != nil || !got.NextAt.Equal(depois) {
		t.Errorf("depois de executar: %+v", got)
	}
	if c, ok, _ := st.Campaign(ctx, id2); !ok || c.OriginID != id || c.Origin() != id || c.State != campaign.StateRunning || c.CreatedBy != "repetição · ana" {
		t.Errorf("a segunda: %+v", c)
	}
	if ts, _ := st.CampaignTargets(ctx, id2, -1); len(ts) != 2 {
		t.Errorf("alvos: %+v", ts)
	}
	if c, ok, _ := st.LatestRun(ctx, id); !ok || c.ID != id2 {
		t.Errorf("a mais nova: %+v", c)
	}
	runs, err := st.CampaignRuns(ctx, id, 10)
	if err != nil || len(runs) != 2 || runs[0].ID != id2 || runs[0].Machines != 2 || runs[1].ID != id || runs[1].Machines != 1 || runs[0].Jobs != 0 || runs[1].CreatedBy != "ana" {
		t.Errorf("execuções: %+v %v", runs, err)
	}
	if runs, _ := st.CampaignRuns(ctx, id, 1); len(runs) != 1 || runs[0].ID != id2 {
		t.Errorf("limite: %+v", runs)
	}

	// A guardada para repetir nasce encerrada: o motor não a vê.
	guardada := base
	guardada.Store()
	id3, err := st.CreateLocatedCampaign(ctx, guardada, alvo("rep-a"))
	if err != nil {
		t.Fatal(err)
	}
	if c, _, _ := st.Campaign(ctx, id3); !campaign.IsStored(c.State, c.Detail) || c.OriginID != 0 || c.Origin() != id3 {
		t.Errorf("guardada: %+v", c)
	}
	andando, _ := st.RunningCampaigns(ctx)
	for _, c := range andando {
		if c.ID == id3 {
			t.Error("a guardada está em andamento")
		}
	}

	// Excluir: a última de uma repetição ligada, não; a que tem outra no conjunto, sim.
	cedo := rep
	cedo.OriginID, cedo.NextAt = id3, due
	if err := st.SetCampaignRepeat(ctx, cedo); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.CampaignRepeats(ctx); len(l) != 2 || l[0].OriginID != id3 || l[1].OriginID != id {
		t.Errorf("pela data: %+v", l)
	}
	encerra := func(id int64) {
		t.Helper()
		if c, _, _ := st.Campaign(ctx, id); !c.Finished() {
			c.State = campaign.StateDone
			if ok, err := st.SaveCampaign(ctx, c, campaign.StateRunning); !ok || err != nil {
				t.Fatal(ok, err)
			}
		}
		if n, err := st.ArchiveCampaigns(ctx, []int64{id}, true, at); n != 1 || err != nil {
			t.Fatal(n, err)
		}
	}
	encerra(id)
	encerra(id2)
	encerra(id3)
	if ok, _ := st.DeleteCampaign(ctx, id3); ok {
		t.Error("excluiu a única de uma repetição ligada")
	}
	if ok, err := st.DeleteCampaign(ctx, id); !ok || err != nil { // a primeira do conjunto: a segunda continua ligada a ele
		t.Errorf("excluir a primeira: %v", err)
	}
	if ok, _ := st.DeleteCampaign(ctx, id2); ok {
		t.Error("excluiu a última que restava")
	}
	if c, ok, _ := st.LatestRun(ctx, id); !ok || c.ID != id2 {
		t.Errorf("sem a primeira: %+v", c)
	}
	// Desligar: some, libera a exclusão, e a execução marcada não sai mais.
	if ok, err := st.StopCampaignRepeat(ctx, id); !ok || err != nil {
		t.Error("desligar", err)
	}
	if ok, _ := st.StopCampaignRepeat(ctx, id); ok {
		t.Error("desligada duas vezes")
	}
	if _, ok, _ := st.CreateRepeatedCampaign(ctx, nova, alvo("rep-a"), depois, depois.AddDate(0, 0, 7)); ok {
		t.Error("desligada, e executou")
	}
	if ok, err := st.DeleteCampaign(ctx, id2); !ok || err != nil {
		t.Errorf("excluir depois de desligar: %v", err)
	}
	if _, ok, err := st.LatestRun(ctx, id); ok || err != nil {
		t.Errorf("conjunto vazio: %t %v", ok, err)
	}
}

func TestRepeticaoMemoria(t *testing.T) { testarRepeticao(t, NewMemory()) }

func TestRepeticaoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarRepeticao(t, NewPostgres(pool))
}
