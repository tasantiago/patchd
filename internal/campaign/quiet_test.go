package campaign_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
)

// Não atrapalhar: o job leva o quiet só ao agente que sabe esperar; o adiado por reunião volta
// quando ela acaba; e, depois de muitas esperas, o job vai sem o quiet em vez de esgotar as
// tentativas e pausar a campanha.
func TestCampanhaNaoAtrapalha(t *testing.T) {
	a := novoAmbiente(t)
	ctx := context.Background()
	a.e.ThirdParty = &planejadorFalso{}
	sabe := true
	a.e.Quiet = func(_ context.Context, id string) (bool, error) { return sabe && id == "a1", nil }
	id := a.cria(campaign.Campaign{Name: "firefox", Type: jobs.TypeThirdParty, App: "firefox", Version: "145.0", Scope: etapas(1),
		TTL: 48 * time.Hour, CreatedBy: "t"})
	ultimo := func(m string) (campaign.JobState, bool, int) {
		t.Helper()
		l, _ := a.st.CampaignJobs(ctx, id, 0)
		var j campaign.JobState
		n := 0
		for _, x := range l {
			if x.MachineID == m {
				n++
				if x.ID > j.ID {
					j = x
				}
			}
		}
		row, _, _ := a.st.JobForMachine(ctx, m, j.ID)
		var job jobs.Job
		if err := json.Unmarshal([]byte(row.Payload), &job); err != nil {
			t.Fatal(err)
		}
		p, err := jobs.ParseThirdPartyParams(job.Params)
		if err != nil {
			t.Fatal(err)
		}
		return j, p.Quiet, n
	}
	a.passo(id, 0)
	if _, q, _ := ultimo("a2"); q {
		t.Error("a2 não anuncia: o agente recusaria o campo")
	}
	quando := time.Duration(0)
	for i := 1; i <= jobs.MaxQuietAttempts; i++ {
		j, q, n := ultimo("a1")
		if !q || n != i {
			t.Fatalf("tentativa %d: quiet %v, %d jobs", i, q, n)
		}
		if ok, _ := a.st.FinishJob(ctx, j.ID, jobs.StatePostponed, "adiado pelo agente: "+jobs.ErrBusy.Error(), a.agora.Add(quando)); !ok {
			t.Fatal("encerrar")
		}
		quando += 10 * time.Minute // bem antes da hora do intervalo: é o fim da reunião que libera
		if n, _ := a.st.MarkJobsUnblocked(ctx, "a1", []int64{j.ID}, a.agora.Add(quando)); n != 1 {
			t.Fatal("liberar")
		}
		if c := a.passo(id, quando+time.Minute); c.State != campaign.StateRunning {
			t.Fatalf("a espera não pausa a campanha: %s %s", c.State, c.Detail)
		}
	}
	if _, q, n := ultimo("a1"); q || n != jobs.MaxQuietAttempts+1 {
		t.Errorf("esperou %d vezes: agora vai sem esperar (quiet %v, %d jobs)", jobs.MaxQuietAttempts, q, n)
	}
}

func TestWithQuiet(t *testing.T) {
	reb, _ := jobs.RebootParamsJSON(30 * time.Minute)
	raw, err := jobs.WithQuiet(jobs.TypeReboot, reb)
	if err != nil {
		t.Fatal(err)
	}
	if p, err := jobs.ParseRebootParams(raw); err != nil || !p.Quiet || p.DelayMinutes != 30 {
		t.Errorf("%+v %v", p, err)
	}
	if raw, err := jobs.WithQuiet(jobs.TypeRescan, json.RawMessage(`{}`)); err != nil || string(raw) != "{}" {
		t.Errorf("a busca não muda: %s %v", raw, err)
	}
	if _, err := jobs.WithQuiet(jobs.TypeReboot, json.RawMessage(`[`)); err == nil {
		t.Error("parâmetros ilegíveis")
	}
}
