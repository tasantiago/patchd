package api

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
)

func TestSituacaoDaMissao(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	antes, depois := agora.Add(-time.Hour), agora.Add(time.Hour)
	for nome, c := range map[string]struct {
		m    store.ShieldMission
		quer string
	}{
		"rascunho":                  {store.ShieldMission{State: "rascunho", StartsAt: antes, EndsAt: depois}, "rascunho"},
		"cancelada depois de feita": {store.ShieldMission{State: "cancelada", CompletedAt: &antes}, "cancelada"},
		"cumprida":                  {store.ShieldMission{State: "publicada", CompletedAt: &antes, StartsAt: antes, EndsAt: depois}, "concluida"},
		"ainda não começou":         {store.ShieldMission{State: "publicada", StartsAt: depois, EndsAt: depois.Add(time.Hour)}, "agendada"},
		"valendo":                   {store.ShieldMission{State: "publicada", StartsAt: antes, EndsAt: depois}, "ativa"},
		"começa agora":              {store.ShieldMission{State: "publicada", StartsAt: agora, EndsAt: depois}, "ativa"},
		"acabou agora":              {store.ShieldMission{State: "publicada", StartsAt: antes, EndsAt: agora}, "encerrada"},
	} {
		if s := missionStatus(c.m, agora); s != c.quer {
			t.Errorf("%s: %s, quero %s", nome, s, c.quer)
		}
		if l := missionStatusLabel(c.quer); l == "" {
			t.Errorf("%s sem nome", c.quer)
		}
	}
}

// A missão coletiva: conta as máquinas do escopo (a sem dado entra no total), grava o progresso e
// conclui uma vez, quando chega à meta; a que não está valendo não anda.
func TestMissaoColetiva(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := t.Context()
	agora := time.Now().UTC()
	a := &api{store: st, logger: slog.New(slog.NewTextHandler(io.Discard, nil)), now: func() time.Time { return agora }}
	in := shieldInputs{buildingID: map[string]int64{"m1": 7, "m2": 7, "m3": 7, "fora": 9}}
	for _, id := range []string{"m1", "m2", "m3", "fora"} {
		if _, err := pool.Exec(ctx, `INSERT INTO machines (id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
		in.machines = append(in.machines, store.ShieldMachine{ID: id})
	}
	pol := shield.Default()
	pol.Enabled, pol.PilotBuildings = true, []int64{7}
	selo := func(ok bool) store.ShieldScore {
		s := store.ShieldScore{}
		s.Result.Sealed = ok
		situacao := shield.Conforme
		if !ok {
			situacao = shield.NaoConforme
		}
		s.Result.Criteria = []shield.CriterionResult{{Criterion: shield.CritReboot, Status: situacao}}
		return s
	}
	// Só o cálculo: o selo, o critério, a máquina sem dado e a de fora do piloto.
	notas := map[string]store.ShieldScore{"m1": selo(true), "m2": selo(false), "fora": selo(true)}
	for _, meta := range []store.MissionGoal{{Percent: 50}, {Percent: 50, Criterion: shield.CritReboot}} {
		if done, total := shieldCollectiveProgress(store.ShieldMission{Goal: meta}, &pol, in, notas); done != 1 || total != 3 {
			t.Errorf("%+v: %d de %d", meta, done, total)
		}
	}

	cria := func(titulo string, pct int, comeca time.Time) int64 {
		t.Helper()
		id, err := st.SaveShieldMission(ctx, store.ShieldMission{Title: titulo, Scope: "coletiva", State: "publicada", XP: 10, CreatedBy: "t",
			Goal: store.MissionGoal{Percent: pct}, StartsAt: comeca, EndsAt: comeca.AddDate(0, 0, 7)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	facil, dificil, futura := cria("Um terço", 33, agora.Add(-time.Hour)), cria("Todas", 100, agora.Add(-time.Hour)), cria("Semana que vem", 1, agora.AddDate(0, 0, 7))
	grava := func(m map[string]store.ShieldScore) {
		t.Helper()
		var l []store.ShieldScore
		for id, x := range m {
			x.MachineID, x.EvaluatedAt, x.ChangedAt = id, agora, agora
			l = append(l, x)
		}
		if err := st.SaveShieldScores(ctx, l); err != nil {
			t.Fatal(err)
		}
	}
	grava(map[string]store.ShieldScore{"m1": selo(true), "m2": selo(false)})
	confere := func() map[int64]store.ShieldMission {
		t.Helper()
		if err := a.shieldCollective(ctx, st, &pol, in, agora); err != nil {
			t.Fatal(err)
		}
		l, err := st.ShieldMissions(ctx, 10)
		if err != nil {
			t.Fatal(err)
		}
		out := map[int64]store.ShieldMission{}
		for _, m := range l {
			out[m.ID] = m
		}
		return out
	}
	m := confere()
	if x := m[facil]; x.CompletedAt == nil || x.Done != 1 || x.Total != 3 {
		t.Errorf("33%% com 1 de 3: %+v", x)
	}
	if x := m[dificil]; x.CompletedAt != nil || x.Done != 1 || x.Total != 3 {
		t.Errorf("a de todas anda, mas não conclui: %+v", x)
	}
	if x := m[futura]; x.CompletedAt != nil || x.Total != 0 {
		t.Errorf("a que não começou não anda: %+v", x)
	}
	quando := *m[facil].CompletedAt
	agora = agora.Add(time.Hour)
	grava(map[string]store.ShieldScore{"m1": selo(true), "m2": selo(true), "m3": selo(true)})
	m = confere()
	if x := m[dificil]; x.CompletedAt == nil || x.Done != 3 {
		t.Errorf("com as três: %+v", x)
	}
	if !m[facil].CompletedAt.Equal(quando) {
		t.Error("a já cumprida não muda de data")
	}
}
