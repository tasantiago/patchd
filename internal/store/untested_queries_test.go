package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/shield"
)

// Consultas que só tinham teste na memória: no PostgreSQL, um erro nelas só apareceria no servidor de verdade.

func TestShieldDiasProtegidosELideres(t *testing.T) {
	st, ctx := shieldDeTeste(t)
	ids, err := st.ShieldTouchAccounts(ctx, map[string]string{`exemplo\ana.souza`: "Ana Souza", `exemplo\rui.lima`: "", `exemplo\sem.xp`: ""})
	if err != nil {
		t.Fatal(err)
	}
	ana, rui := ids[`exemplo\ana.souza`], ids[`exemplo\rui.lima`]
	day, p := time.Date(2026, 11, 24, 0, 0, 0, 0, time.UTC), shield.Default()
	for id, days := range map[int64]int{ana: 3, rui: 1} {
		s := shield.Streak{}
		for i := range days {
			d := day.AddDate(0, 0, i)
			s.Step(d, shield.DayProtected)
			if _, err := st.CommitShield(ctx, ShieldCommit{PlayerID: id, Day: d, Streak: &s, Events: shield.DayXP(&p, d, shield.DayProtected, s)}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if n, err := st.ShieldProtectedDaysOf(ctx, ana, day.AddDate(0, 0, 1), day.AddDate(0, 0, 9)); err != nil || n != 2 {
		t.Fatalf("dias da Ana desde o segundo: %d %v", n, err)
	}
	all, err := st.ShieldProtectedDaysBetween(ctx, day, day.AddDate(0, 0, 2))
	if err != nil || len(all) != 2 || all[ana] != 3 || all[rui] != 1 {
		t.Fatalf("%v %v", all, err)
	}
	top, err := st.ShieldLeaders(ctx, time.Now().Add(-time.Hour), 10)
	if err != nil || len(top) != 2 || top[0].DisplayName != "Ana Souza" || top[0].XP <= top[1].XP || top[0].Protected != 3 || top[1].Account != `exemplo\rui.lima` {
		t.Fatalf("%+v %v", top, err)
	}
	if top, _ := st.ShieldLeaders(ctx, time.Now().Add(time.Hour), 10); len(top) != 0 {
		t.Fatalf("quem não foi visto desde então entrou: %+v", top)
	}
}

func TestUltimaHoraDoDesempenho(t *testing.T) {
	st, ctx := shieldDeTeste(t)
	if h, err := st.PerfLastHour(ctx); err != nil || !h.IsZero() {
		t.Fatalf("sem nenhuma: %v %v", h, err)
	}
	at := time.Date(2026, 11, 24, 10, 40, 0, 0, time.UTC)
	if _, err := st.pool.Exec(ctx, `INSERT INTO perf_samples (machine_id, at, cpu, mem, disks) VALUES ('m-a', $1, 10, 20, '{"C:": 40}')`, at); err != nil {
		t.Fatal(err)
	}
	if n, err := st.RollupPerf(ctx, at.Add(-time.Hour), at.Add(time.Hour)); err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if h, err := st.PerfLastHour(ctx); err != nil || !h.Equal(at.Truncate(time.Hour)) {
		t.Fatalf("%v %v", h, err)
	}
}

func TestQuantasMaquinasReceberamAPergunta(t *testing.T) {
	st, ctx := shieldDeTeste(t)
	id, err := st.CreateQuestion(ctx, Question{Sensor: "processo", Arg: "x.exe", Target: "todas as máquinas", Machines: 5, CreatedBy: "ana.souza"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetQuestionMachines(ctx, id, 3); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.pool.QueryRow(ctx, `SELECT machines FROM questions WHERE id = $1`, id).Scan(&n); err != nil || n != 3 {
		t.Fatalf("%d %v", n, err)
	}
}

func TestAppleBlueprintEAutenticacao(t *testing.T) {
	pg, _, _, _ := newAppleTest(t)
	ctx := context.Background()
	b := ab.Blueprint{ID: "bp-9", Attributes: ab.BlueprintAttributes{Name: "Sala 1"}, Authorized: true, CreatedByPatchD: true}
	if err := pg.RecordBlueprint(ctx, b, "ana.souza"); err != nil {
		t.Fatal(err)
	}
	b.Attributes.Name, b.Authorized = "Sala 2", false
	if err := pg.RecordBlueprint(ctx, b, "ana.souza"); err != nil {
		t.Fatal(err)
	}
	var raw []byte
	var authorized bool
	if err := pg.pool.QueryRow(ctx, `SELECT observation, authorized FROM apple_business_blueprints WHERE id = 'bp-9'`).Scan(&raw, &authorized); err != nil {
		t.Fatal(err)
	}
	var got ab.Blueprint
	if err := json.Unmarshal(raw, &got); err != nil || got.Attributes.Name != "Sala 2" || !authorized {
		t.Fatalf("a autorização dada não muda por uma nova leitura: %+v %v %v", got, authorized, err)
	}

	at := time.Date(2026, 11, 24, 10, 0, 0, 0, time.UTC)
	var rev int64
	if err := pg.pool.QueryRow(ctx, `SELECT revision FROM apple_business_integrations WHERE id = 1`).Scan(&rev); err != nil {
		t.Fatal(err)
	}
	read := func() (s string) {
		if err := pg.pool.QueryRow(ctx, `SELECT coalesce(configuration->>'authenticated_at', '') FROM apple_business_integrations WHERE id = 1`).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	antes := read()
	if err := pg.RecordAuthentication(ctx, rev+1, at); err != nil || read() != antes {
		t.Fatalf("a configuração já era outra, e a data entrou: %q %v", read(), err)
	}
	if err := pg.RecordAuthentication(ctx, rev, at); err != nil || read() != at.Format(time.RFC3339) {
		t.Fatalf("%q %v", read(), err)
	}
}
