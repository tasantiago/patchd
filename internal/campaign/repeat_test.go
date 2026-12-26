package campaign

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/window"
)

func fuso(t *testing.T, nome string) *time.Location {
	t.Helper()
	l, err := time.LoadLocation(nome)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestProximaRepeticao(t *testing.T) {
	pvh := fuso(t, "America/Porto_Velho") // −04, sem horário de verão
	seg, err := window.ParseDays("seg,qua")
	if err != nil {
		t.Fatal(err)
	}
	as8 := 8 * time.Hour
	for _, c := range []struct {
		nome     string
		r        Repeat
		de, quer string
		texto    string
	}{
		{nome: "semana, no mesmo dia mais tarde", r: Repeat{Kind: RepeatWeekly, Days: seg, Start: as8}, de: "2026-12-28 07:59", quer: "2026-12-28 08:00", texto: "toda semana (seg, qua), às 08:00"},
		{nome: "semana, na própria hora vai para a seguinte", r: Repeat{Kind: RepeatWeekly, Days: seg, Start: as8}, de: "2026-12-28 08:00", quer: "2026-12-30 08:00"},
		{nome: "semana, atravessa o ano", r: Repeat{Kind: RepeatWeekly, Days: seg, Start: as8}, de: "2026-12-30 09:00", quer: "2027-01-04 08:00"},
		{nome: "um dia só, uma semana depois", r: Repeat{Kind: RepeatWeekly, Days: 1, Start: as8}, de: "2026-12-28 08:00", quer: "2027-01-04 08:00"},
		{nome: "todo dia", r: Repeat{Kind: RepeatWeekly, Days: window.AllDays, Start: 0}, de: "2026-12-31 00:00", quer: "2027-01-01 00:00", texto: "todo dia, às 00:00"},
		{nome: "mês, ainda neste", r: Repeat{Kind: RepeatMonthly, Day: 28, Start: 23*time.Hour + 59*time.Minute}, de: "2026-02-28 12:00", quer: "2026-02-28 23:59", texto: "todo mês, no dia 28, às 23:59"},
		{nome: "mês, no outro ano", r: Repeat{Kind: RepeatMonthly, Day: 5, Start: as8}, de: "2026-12-26 12:00", quer: "2027-01-05 08:00"},
		// Segunda terça-feira: 08/12/2026, 12/01/2027 e, quando o mês começa na terça, 08/09/2026.
		{nome: "segunda terça", r: Repeat{Kind: RepeatPatch, Day: 0, Start: as8}, de: "2026-12-26 12:00", quer: "2027-01-12 08:00", texto: "todo mês, na segunda terça-feira, às 08:00"},
		{nome: "o mês começa na terça", r: Repeat{Kind: RepeatPatch, Day: 0, Start: as8}, de: "2026-09-01 00:00", quer: "2026-09-08 08:00"},
		{nome: "o mês começa na quarta", r: Repeat{Kind: RepeatPatch, Day: 0, Start: as8}, de: "2026-07-01 00:00", quer: "2026-07-14 08:00"},
		{nome: "três dias depois", r: Repeat{Kind: RepeatPatch, Day: 3, Start: as8}, de: "2026-12-09 00:00", quer: "2026-12-11 08:00", texto: "todo mês, 3 dias depois da segunda terça-feira, às 08:00"},
		{nome: "um dia depois", r: Repeat{Kind: RepeatPatch, Day: 1, Start: as8}, de: "2026-12-09 08:00", quer: "2027-01-13 08:00", texto: "todo mês, no dia seguinte à segunda terça-feira, às 08:00"},
	} {
		c.r.Location = pvh
		de, err1 := time.ParseInLocation("2006-01-02 15:04", c.de, pvh)
		if err1 != nil {
			t.Fatal(err1)
		}
		if got := c.r.Next(de).In(pvh).Format("2006-01-02 15:04"); got != c.quer {
			t.Errorf("%s: %s, quer %s", c.nome, got, c.quer)
		}
		if c.texto != "" && c.r.String() != c.texto {
			t.Errorf("%s: %q, quer %q", c.nome, c.r.String(), c.texto)
		}
	}
	// Com horário de verão, a hora local fica a mesma (08:00 em Lisboa: 08:00 UTC no inverno, 07:00 no verão).
	lis := Repeat{Kind: RepeatWeekly, Days: 1 << 6, Start: as8, Location: fuso(t, "Europe/Lisbon")}
	if a := lis.Next(time.Date(2026, 3, 22, 12, 0, 0, 0, time.UTC)); !a.Equal(time.Date(2026, 3, 29, 7, 0, 0, 0, time.UTC)) {
		t.Errorf("horário de verão: %s", a)
	}
	// Em dois anos, cada data vem depois da outra e cai no dia certo.
	for _, dias := range []int{0, 7, MaxPatchDays} {
		r := Repeat{Kind: RepeatPatch, Day: dias, Start: as8, Location: pvh}
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		for range 24 {
			n := r.Next(at)
			l := n.In(pvh).AddDate(0, 0, -dias)
			if !n.After(at) || l.Weekday() != time.Tuesday || l.Day() < 8 || l.Day() > 14 {
				t.Fatalf("%d dias depois de %s: %s", dias, at, n)
			}
			at = n
		}
		if at.Year() != 2027 || at.In(pvh).Month() != time.December {
			t.Errorf("%d dias: 24 execuções terminam em %s", dias, at)
		}
	}
}

func TestRepeticaoInvalida(t *testing.T) {
	ok := Repeat{Kind: RepeatWeekly, Days: 1, Location: time.UTC}
	if err := ok.Validate(); err != nil {
		t.Fatal(err)
	}
	for nome, muda := range map[string]func(*Repeat){
		"sem fuso":        func(r *Repeat) { r.Location = nil },
		"sem dia":         func(r *Repeat) { r.Days = 0 },
		"dia fora do bit": func(r *Repeat) { r.Days = 0xff },
		"hora 24":         func(r *Repeat) { r.Start = 24 * time.Hour },
		"hora negativa":   func(r *Repeat) { r.Start = -time.Minute },
		"segundos":        func(r *Repeat) { r.Start = time.Second },
		"ritmo":           func(r *Repeat) { r.Kind = "ano" },
		"dia 29":          func(r *Repeat) { r.Kind, r.Day = RepeatMonthly, 29 },
		"dia 0":           func(r *Repeat) { r.Kind, r.Day = RepeatMonthly, 0 },
		"15 depois":       func(r *Repeat) { r.Kind, r.Day = RepeatPatch, 15 },
	} {
		r := ok
		muda(&r)
		if r.Validate() == nil || !r.Next(time.Now()).IsZero() {
			t.Errorf("%s: aceita", nome)
		}
	}
}

// A repetição encerra a que o servidor pausou, e só ela.
func TestDarLugarAProxima(t *testing.T) {
	for _, c := range []struct {
		state, detail string
		ok            bool
	}{{StatePaused, "Sede: 3 job(s) sem sucesso", true}, {StatePaused, "pausada por ana", false}, {StateRunning, "", false}, {StateDone, "", false}} {
		st := &stMudar{}
		_, err := Change(t.Context(), st, Campaign{ID: 1, State: c.state, Detail: c.detail}, OpReplace, "repetição")
		if (err == nil) != c.ok {
			t.Errorf("%s %q: %v", c.state, c.detail, err)
		}
		if c.ok && (st.c.State != StateCanceled || st.c.Detail != "encerrada pela repetição; estava pausada: Sede: 3 job(s) sem sucesso") {
			t.Errorf("ficou %+v", st.c)
		}
	}
	n := Campaign{ID: 7, Name: "x", State: StateCanceled, Detail: "y", Notes: []string{"z"}, CreatedBy: "ana", CurrentIdx: 1, Scope: &Scope{}, AutoResend: 2}.Again()
	if n.ID != 0 || n.OriginID != 7 || n.State != "" || n.Detail != "" || n.Notes != nil || n.CreatedBy != "" || n.CurrentIdx != 0 || n.Scope != nil || n.Name != "x" || n.AutoResend != 2 {
		t.Errorf("de novo: %+v", n)
	}
	if o := (Campaign{ID: 9, OriginID: 7}).Again().OriginID; o != 7 {
		t.Errorf("a terceira aponta para a primeira: %d", o)
	}
}

// stMudar guarda a campanha gravada.
type stMudar struct{ c Campaign }

func (s *stMudar) SaveCampaign(_ context.Context, c Campaign, _ string) (bool, error) {
	s.c = c
	return true, nil
}
func (s *stMudar) CampaignJobs(context.Context, int64, int) ([]JobState, error) { return nil, nil }
func (s *stMudar) CancelJob(context.Context, int64, string) (bool, error)       { return true, nil }
