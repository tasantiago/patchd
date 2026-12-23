package campaign_test

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/window"
)

// Na campanha de todas as atualizações, o Mac recebe a encomenda dele (docs/macos.md): já, mesmo com janela,
// para poder acordar sozinho; e só com janela ele pode reiniciar sem a pessoa.
func TestCampanhaLevaOMac(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	a.e.Pending = func(_ context.Context, id string) ([]protocol.PendingItem, bool, error) {
		return []protocol.PendingItem{{ID: "CVE-2026-1", FixedIn: "26.7.5"}}, true, nil
	}
	prazo := a.agora.Add(7 * 24 * time.Hour)
	a.e.MacDeadline = func(time.Time) time.Time { return prazo }
	a.e.MacUpdates = func(_ context.Context, id string) ([]jobs.MacUpdate, string, error) {
		if id == "a2" {
			return nil, "agente do Mac anterior (atualize o agente)", nil
		}
		return []jobs.MacUpdate{{Label: "macOS Tahoe 26.7.5-25G450", Version: "26.7.5"}}, "", nil
	}
	pub := a.e.Key.Public().(ed25519.PublicKey)
	job := func(id string) (jobs.Job, jobs.MacUpdateParams) {
		t.Helper()
		env, _ := a.st.DeliverJobs(ctx, id, a.agora)
		if len(env) != 1 {
			t.Fatalf("%s: %d jobs entregues", id, len(env))
		}
		j, err := jobs.Verify(pub, env[0], id, a.agora, 0)
		p, perr := jobs.ParseMacUpdateParams(j.Params)
		if err != nil || perr != nil || j.Type != jobs.TypeMacUpdate {
			t.Fatalf("%s: %+v %v %v", id, j, err, perr)
		}
		return j, p
	}

	// Com prazo, sem janela: baixa, e a pessoa escolhe a hora.
	id := a.cria(campaign.Campaign{Name: "sem janela", Type: campaign.TypeOSAll, Scope: etapas(0, 1, 2), TTL: 24 * time.Hour, CreatedBy: "t"})
	a.passo(id, 0)
	if _, p := job("p1"); p.AloneUntil != nil || p.Start != nil || p.Deadline == nil || !p.Deadline.Equal(prazo) || p.Labels()[0] != "macOS Tahoe 26.7.5-25G450" {
		t.Errorf("sem janela: %+v", p)
	}
	a.encerra(id, 0, jobs.StateDone)
	c := a.passo(id, time.Minute)
	job("a1")
	if c.Notes[1] != "etapa 1: 1 job(s); fora: 1 agente do Mac anterior (atualize o agente)" {
		t.Errorf("notas: %q", c.Notes)
	}

	// Em horário fixo: a encomenda vai já, com a janela dentro dela.
	noite := &window.Window{Days: window.AllDays, Start: 2 * time.Hour, Duration: 3 * time.Hour, Location: time.UTC}
	ini, fim := noite.Next(a.agora, jobs.MinTTL)
	id = a.cria(campaign.Campaign{Name: "de madrugada", Type: campaign.TypeOSAll, Scope: etapas(0, 1, 2), Daily: noite, CreatedBy: "t"})
	a.passo(id, 3*time.Minute)
	j, p := job("p1")
	if !j.NotBefore.IsZero() || p.Start == nil || !p.Start.Equal(ini) || p.AloneUntil == nil || !p.AloneUntil.Equal(fim) || j.NotAfter.Before(fim.Add(-time.Minute)) {
		t.Errorf("na janela de %s a %s: %+v %+v", ini, fim, j, p)
	}
	if p.Account != "" {
		t.Errorf("sem quem autorize: %+v", p.MacAuthority)
	}
	// Na janela, vai junto quem autoriza no Apple Silicon. Sem janela, a pessoa escolhe a hora, e a senha não viaja à toa.
	quem := jobs.MacAuthority{Account: "suporte", Password: base64.StdEncoding.EncodeToString(make([]byte, 80)), BoxKey: "0123456789ab"}
	a.e.MacAuthority = func(context.Context, string) (jobs.MacAuthority, error) { return quem, nil }
	for nome, c := range map[string]campaign.Campaign{"com janela": {Daily: noite}, "de novo sem janela": {TTL: 24 * time.Hour}} {
		c.Name, c.Type, c.Scope, c.CreatedBy = nome, campaign.TypeOSAll, etapas(0, 1, 2), "t"
		a.passo(a.cria(c), 4*time.Minute)
		if _, p := job("p1"); (p.MacAuthority == quem) != (nome == "com janela") || (p.AloneUntil != nil) != (nome == "com janela") {
			t.Errorf("%s: %+v", nome, p)
		}
	}

	bad := campaign.Campaign{Name: "x", Type: jobs.TypeMacUpdate, Scope: etapas(0, 1, 2), TTL: 24 * time.Hour, CreatedBy: "t"}
	if err := bad.Validate(); err == nil || !strings.Contains(err.Error(), "todas as atualizações do sistema") {
		t.Errorf("campanha só do macos_update: %v", err)
	}
}
