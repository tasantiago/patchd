package campaign_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
)

// planejadorLinux decide também a instalação no Linux.
type planejadorLinux struct {
	planejadorFalso
	motivoLinux string
}

func (p *planejadorLinux) LinuxReady(string) string { return p.motivoLinux }

func (p *planejadorLinux) LinuxJob(_ context.Context, id, app string) (*jobs.InstallParams, string, error) {
	if skip, ok := p.decisao[id]; ok {
		return nil, skip, nil
	}
	return &jobs.InstallParams{App: app, Name: "VLC", LinuxPackages: jobs.LinuxPackages{Apt: []string{"vlc"}}}, "", nil
}

func TestCampanhaDeInstalarNoLinux(t *testing.T) {
	boa := campaign.Campaign{Name: "vlc", Type: jobs.TypeInstall, App: "vlc", Scope: etapas(0, 1), TTL: 24 * time.Hour, CreatedBy: "t"}
	if err := boa.Validate(); err != nil || boa.Target() != "vlc nos computadores com Linux" {
		t.Errorf("%v %q", err, boa.Target())
	}
	for nome, muda := range map[string]func(*campaign.Campaign){
		"sem programa": func(c *campaign.Campaign) { c.App = "" },
		"com versão":   func(c *campaign.Campaign) { c.Version = "3.0" },
	} {
		c := boa
		if muda(&c); c.Validate() == nil || !strings.Contains(c.Validate().Error(), "sem versão") {
			t.Errorf("%s: %v", nome, c.Validate())
		}
	}

	a := novoAmbiente(t)
	plan := &planejadorLinux{planejadorFalso: planejadorFalso{decisao: map[string]string{"a2": "não é Linux"}}}
	a.e.ThirdParty = plan
	id := a.cria(boa)
	a.passo(id, 0)
	env, _ := a.st.DeliverJobs(context.Background(), "p1", a.agora)
	var j jobs.Job
	if len(env) != 1 || json.Unmarshal([]byte(env[0].Payload), &j) != nil {
		t.Fatalf("%+v", env)
	}
	if p, err := jobs.ParseInstallParams(j.Params); err != nil || j.Type != jobs.TypeInstall || p.App != "vlc" || p.Apt[0] != "vlc" {
		t.Errorf("%+v %v", p, err)
	}
	a.encerra(id, 0, jobs.StateDone)
	// O programa saiu da lista antes da etapa 1: a campanha pausa.
	plan.motivoLinux = "o programa vlc saiu da lista do Linux"
	a.passo(id, time.Minute)
	c := a.passo(id, 2*time.Minute)
	if c.State != campaign.StatePaused || !strings.Contains(c.Detail, "saiu da lista do Linux") {
		t.Fatalf("fora da lista: %+v", c)
	}
	plan.motivoLinux = ""
	if err := campaign.Resume(&c); err != nil {
		t.Fatal(err)
	}
	if ok, _ := a.st.SaveCampaign(context.Background(), c, campaign.StatePaused); !ok {
		t.Fatal("retomar")
	}
	if c = a.passo(id, 3*time.Minute); len(c.Notes) != 2 || c.Notes[1] != "etapa 1: 1 job(s); fora: 1 não é Linux" {
		t.Errorf("etapa 1: %+v", c.Notes)
	}
	// Um planejador que não conhece o Linux, ou nenhum: pausa com o motivo.
	a.e.ThirdParty = &planejadorFalso{}
	if c := a.passo(a.cria(boa), 4*time.Minute); c.State != campaign.StatePaused || !strings.Contains(c.Detail, "sem as regras de terceiros") {
		t.Errorf("sem planejador: %+v", c)
	}
}
