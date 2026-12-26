package main

import (
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

type semTrava struct{}

func (semTrava) WithAdvisoryLock(ctx context.Context, _ int64, fn func(context.Context) error) (bool, error) {
	return true, fn(ctx)
}

// O laço cria as repetições antes do passo do motor, e um erro nelas não segura as campanhas em andamento.
func TestLacoDasCampanhasComRepeticao(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	st := store.NewMemory()
	if _, err := st.SaveInventory(ctx, "m1", protocol.InventoryReport{SchemaVersion: 1, Hash: "m1"}); err != nil {
		t.Fatal(err)
	}
	_, key, err := jobs.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	feito := make(chan struct{})
	go func() {
		defer close(feito)
		campaignLoop(ctx, slog.New(slog.DiscardHandler), semTrava{}, &campaign.Engine{Store: st, Key: key, Logger: slog.New(slog.DiscardHandler)}, func(ctx context.Context, _ time.Time) error {
			var err error
			id, err = st.CreateLocatedCampaign(ctx, campaign.Campaign{Name: "x", Type: jobs.TypeRescan, TTL: time.Hour,
				Scope: &campaign.Scope{Unlocated: true, Stages: []campaign.Stage{{Label: "Todos", Machines: 1}}}}, []campaign.Target{{MachineID: "m1", Via: campaign.ViaUnlocated}})
			return errors.Join(err, errors.New("outra repetição com problema"))
		})
	}()
	ate := time.Now().Add(20 * time.Second)
	for {
		if l, _ := st.Campaigns(ctx, 1); len(l) == 1 && l[0].LaunchedIdx == 0 {
			break // o motor andou na mesma passada
		}
		if time.Now().After(ate) {
			t.Fatal("a campanha criada pela repetição não andou")
		}
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-feito
	if js, err := st.CampaignJobs(t.Context(), id, 0); err != nil || len(js) != 1 {
		t.Errorf("jobs: %+v %v", js, err)
	}
}
