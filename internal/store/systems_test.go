package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/uptime"
)

type contratoSistemas interface {
	Systems(ctx context.Context) ([]System, error)
	SaveSystem(ctx context.Context, s System) (int64, error)
	DeleteSystem(ctx context.Context, id int64) (bool, error)
	SaveSystemChecks(ctx context.Context, list []SystemCheck) error
	SystemOutages(ctx context.Context, since time.Time, limit int) ([]SystemOutage, error)
	SetSystemMaintenance(ctx context.Context, id int64, m *Maintenance, by string, at time.Time) error
}

// A queda dentro da manutenção é prevista; se a janela acaba e ele não volta, a prevista termina ali e começa outra.
func testarManutencao(t *testing.T, st contratoSistemas) {
	ctx, t0 := context.Background(), time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	min := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	const end = "https://processo.exemplo.local/"
	id, err := st.SaveSystem(ctx, System{Name: "Processo", Address: end, UpdatedAt: t0, UpdatedBy: "ana"})
	if err != nil {
		t.Fatal(err)
	}
	marca := func(m *Maintenance) {
		t.Helper()
		if err := st.SetSystemMaintenance(ctx, id, m, "bia\x00", t0); err != nil {
			t.Fatal(err)
		}
	}
	confere := func(status string, desde, em int, c uptime.Change) {
		t.Helper()
		if err := st.SaveSystemChecks(ctx, []SystemCheck{{ID: id, Address: end, State: uptime.State{Status: status, Since: min(desde), CheckedAt: min(em), Reason: "parado"}, Change: c}}); err != nil {
			t.Fatal(err)
		}
	}
	quedas := func(quer string) {
		t.Helper()
		l, err := st.SystemOutages(ctx, t0, 10)
		s := ""
		for _, o := range slices.Backward(l) {
			fim := "aberta"
			if o.End != nil {
				fim = fmt.Sprint(int(o.End.Sub(t0).Minutes()))
			}
			s += fmt.Sprintf("[%d-%s %v %s]", int(o.Start.Sub(t0).Minutes()), fim, o.Planned, o.Reason)
		}
		if err != nil || s != quer {
			t.Fatalf("quedas %s, era %s (%v)", s, quer, err)
		}
	}
	marca(&Maintenance{From: min(60), Until: min(120), Note: "Versão nova.\x00"})
	l, err := st.Systems(ctx)
	if m := l[0].Maint; err != nil || m == nil || !m.From.Equal(min(60)) || !m.Until.Equal(min(120)) || m.Note != "Versão nova.\uFFFD" || l[0].UpdatedBy != "bia\uFFFD" || !m.Ahead(min(59)) || m.Ahead(min(60)) || m.During(min(59)) || !m.During(min(60)) || m.During(min(120)) {
		t.Fatalf("%+v %v", m, err)
	}
	if _, err := st.SaveSystem(ctx, System{ID: id, Name: "Processo", Address: end, Hint: "outro", UpdatedAt: t0, UpdatedBy: "ana"}); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Systems(ctx); l[0].Maint == nil {
		t.Error("alterar o cadastro não desmarca")
	}
	confere(uptime.Down, 20, 22, uptime.Fell) // antes da janela: é uma queda
	confere(uptime.Up, 30, 30, uptime.Back)
	confere(uptime.Down, 55, 57, uptime.Fell) // um pouco antes da hora: já é a manutenção
	quedas("[20-30 false parado][55-aberta true parado]")
	confere(uptime.Up, 80, 80, uptime.Back)
	confere(uptime.Down, 90, 92, uptime.Fell)
	confere(uptime.Down, 90, 119, uptime.None)
	quedas("[20-30 false parado][55-80 true parado][90-aberta true parado]")
	confere(uptime.Down, 90, 121, uptime.None) // passou da hora
	confere(uptime.Down, 90, 122, uptime.None)
	quedas("[20-30 false parado][55-80 true parado][90-120 true parado][120-aberta false " + overrun + "parado]")
	confere(uptime.Up, 130, 130, uptime.Back)
	quedas("[20-30 false parado][55-80 true parado][90-120 true parado][120-130 false " + overrun + "parado]")
	// Cancelada no meio, a queda em aberto deixa de ser prevista.
	marca(&Maintenance{From: min(200), Until: min(300)})
	confere(uptime.Down, 210, 212, uptime.Fell)
	marca(nil)
	if l, _ := st.Systems(ctx); l[0].Maint != nil {
		t.Errorf("%+v", l[0].Maint)
	}
	confere(uptime.Down, 210, 400, uptime.None)
	quedas("[20-30 false parado][55-80 true parado][90-120 true parado][120-130 false " + overrun + "parado][210-aberta false parado]")
	if err := st.SetSystemMaintenance(ctx, 999, nil, "ana", t0); !errors.Is(err, ErrNoSystem) {
		t.Error(err)
	}
	confere(uptime.Up, 410, 410, uptime.Back)
	// Esticada com o sistema parado, segue prevista; remarcada para outro dia, não: ele está fora, e agora não é hora dela.
	remarca := func(em, de, ate int) {
		t.Helper()
		if err := st.SetSystemMaintenance(ctx, id, &Maintenance{From: min(de), Until: min(ate)}, "bia", min(em)); err != nil {
			t.Fatal(err)
		}
	}
	ultima := func(quer string) {
		t.Helper()
		l, err := st.SystemOutages(ctx, t0, 1)
		if err != nil || fmt.Sprintf("%d %v %v", int(l[0].Start.Sub(t0).Minutes()), l[0].End == nil, l[0].Planned) != quer {
			t.Fatalf("%+v %v, era %s", l, err, quer)
		}
	}
	remarca(420, 500, 560)
	confere(uptime.Down, 505, 507, uptime.Fell)
	remarca(550, 500, 620)
	confere(uptime.Down, 505, 600, uptime.None)
	ultima("505 true true")
	remarca(601, 3000, 3060)
	ultima("505 true false")
	s := System{Maint: &Maintenance{From: min(60), Until: min(120)}, State: uptime.State{Status: uptime.Down, Since: min(55)}}
	for em, quer := range map[int][2]bool{49: {false, false}, 55: {true, false}, 119: {true, false}, 120: {false, true}, 500: {false, true}} {
		if s.Maintaining(min(em)) != quer[0] || s.Overran(min(em)) != quer[1] {
			t.Errorf("aos %d min: %v %v", em, s.Maintaining(min(em)), s.Overran(min(em)))
		}
	}
	if s.State.Since = min(20); s.Overran(min(130)) || !s.Maintaining(min(61)) { // já estava fora antes dela
		t.Error("caiu antes da manutenção: não foi ela")
	}
	if s.State.Status = uptime.Up; s.Maintaining(min(55)) || !s.Maintaining(min(60)) || s.Overran(min(130)) {
		t.Error("no ar, só na hora marcada")
	}
	if s.Maint = nil; s.Maintaining(t0) || s.Overran(t0) || s.Maint.During(t0) || s.Maint.Ahead(t0) || s.Maint.covers(t0) {
		t.Error("sem manutenção")
	}
}

func TestManutencaoMemoria(t *testing.T) { testarManutencao(t, NewMemory()) }

func TestManutencaoPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarManutencao(t, NewPostgres(pool))
	// O banco também recusa a janela ao contrário.
	if err := NewPostgres(pool).SetSystemMaintenance(context.Background(), 1, &Maintenance{From: time.Now(), Until: time.Now().Add(-time.Hour)}, "ana", time.Now()); err == nil {
		t.Error("janela ao contrário")
	}
}

func testarSistemas(t *testing.T, st contratoSistemas) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	min := func(n int) time.Time { return t0.Add(time.Duration(n) * time.Minute) }
	salva := func(s System) int64 {
		t.Helper()
		s.UpdatedBy = "ana"
		id, err := st.SaveSystem(ctx, s)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	pje := salva(System{Name: "Processo eletrônico\x00", Address: "https://processo.exemplo.local/", Hint: "Use o plantão.", Shown: true, Balloon: true, UpdatedAt: t0})
	mail := salva(System{Name: "e-mail", Address: "mail.exemplo.local:443", UpdatedAt: t0})
	if _, err := st.SaveSystem(ctx, System{Name: "E-MAIL", Address: "x.exemplo.local:1", UpdatedAt: t0, UpdatedBy: "ana"}); !errors.Is(err, ErrSystemName) {
		t.Errorf("nome repetido: %v", err)
	}
	if _, err := st.SaveSystem(ctx, System{ID: 999, Name: "sumiu", Address: "x.exemplo.local:1", UpdatedAt: t0, UpdatedBy: "ana"}); !errors.Is(err, ErrNoSystem) {
		t.Errorf("inexistente: %v", err)
	}
	ler := func() map[int64]System {
		t.Helper()
		l, err := st.Systems(ctx)
		if err != nil {
			t.Fatal(err)
		}
		m := map[int64]System{}
		for _, s := range l {
			m[s.ID] = s
		}
		return m
	}
	l, err := st.Systems(ctx)
	if err != nil || len(l) != 2 || l[0].ID != mail || l[1].Name != "Processo eletrônico\uFFFD" || !l[1].Shown || !l[1].Balloon || l[0].Shown || l[1].Hint != "Use o plantão." ||
		!l[1].CreatedAt.Equal(t0) || l[1].State != (uptime.State{}) {
		t.Fatalf("%+v %v", l, err)
	}
	confere := func(id int64, endereco string, s uptime.State, c uptime.Change) {
		t.Helper()
		if err := st.SaveSystemChecks(ctx, []SystemCheck{{ID: id, Address: endereco, State: s, Change: c}}); err != nil {
			t.Fatal(err)
		}
	}
	const end = "https://processo.exemplo.local/"
	no := uptime.State{Status: uptime.Up, Since: t0, CheckedAt: min(1), Took: 1234 * time.Microsecond, Slow: true, Note: "nota", CertUntil: min(9999)}
	confere(pje, end, no, uptime.None)
	if s := ler()[pje].State; s.Status != uptime.Up || !s.Since.Equal(t0) || !s.CheckedAt.Equal(min(1)) || s.Took != time.Millisecond || !s.Slow || s.Note != "nota" || !s.CertUntil.Equal(min(9999)) {
		t.Errorf("no ar: %+v", s)
	}
	fora := uptime.State{Status: uptime.Down, Since: min(5), CheckedAt: min(7), Reason: "recusou"}
	confere(pje, end, fora, uptime.Fell)
	confere(pje, end, fora, uptime.Fell) // outro servidor viu o mesmo: uma queda só
	if s := ler()[pje].State; s.Status != uptime.Down || s.Reason != "recusou" || s.Slow || !s.CertUntil.IsZero() {
		t.Errorf("fora: %+v", s)
	}
	q, err := st.SystemOutages(ctx, min(500), 10)
	if err != nil || len(q) != 1 || q[0].SystemID != pje || q[0].End != nil || !q[0].Start.Equal(min(5)) || q[0].Reason != "recusou" || !q[0].Shown || q[0].Name == "" {
		t.Fatalf("em aberto: %+v %v", q, err)
	}
	confere(pje, end, uptime.State{Status: uptime.Up, Since: min(20), CheckedAt: min(21)}, uptime.Back)
	q, _ = st.SystemOutages(ctx, min(19), 10)
	if len(q) != 1 || q[0].End == nil || !q[0].End.Equal(min(20)) {
		t.Errorf("terminada: %+v", q)
	}
	if q, _ = st.SystemOutages(ctx, min(20), 10); len(q) != 0 {
		t.Errorf("terminou antes de since: %+v", q)
	}
	// O resultado do endereço antigo não vale para o novo, e trocar o endereço encerra a queda.
	confere(mail, "mail.exemplo.local:443", uptime.State{Status: uptime.Down, Since: min(30), CheckedAt: min(31)}, uptime.Fell)
	salva(System{ID: mail, Name: "Correio", Address: "correio.exemplo.local:443", Shown: true, UpdatedAt: min(40)})
	confere(mail, "mail.exemplo.local:443", uptime.State{Status: uptime.Down, Since: min(30), CheckedAt: min(41)}, uptime.Fell)
	if s := ler()[mail]; s.State != (uptime.State{}) || s.Name != "Correio" || !s.Shown || !s.CreatedAt.Equal(t0) || !s.UpdatedAt.Equal(min(40)) {
		t.Errorf("endereço trocado: %+v", s)
	}
	if q, _ = st.SystemOutages(ctx, min(0), 1); len(q) != 1 || q[0].Name != "Correio" || q[0].End == nil || !q[0].End.Equal(min(40)) {
		t.Errorf("queda do endereço antigo: %+v", q)
	}
	// Mudar só o texto não perde a situação.
	confere(mail, "correio.exemplo.local:443", uptime.State{Status: uptime.Up, Since: min(45), CheckedAt: min(45)}, uptime.None)
	salva(System{ID: mail, Name: "Correio", Address: "correio.exemplo.local:443", Hint: "outro", UpdatedAt: min(50)})
	if s := ler()[mail]; s.State.Status != uptime.Up || s.Hint != "outro" || s.Shown {
		t.Errorf("só o texto: %+v", s)
	}
	if ok, err := st.DeleteSystem(ctx, pje); !ok || err != nil {
		t.Error("apagar", err)
	}
	if ok, _ := st.DeleteSystem(ctx, pje); ok {
		t.Error("apagar de novo")
	}
	if q, _ = st.SystemOutages(ctx, t0, 10); len(q) != 1 || q[0].SystemID != mail {
		t.Errorf("o histórico vai junto: %+v", q)
	}
	for i := range MaxSystems {
		_, err = st.SaveSystem(ctx, System{Name: fmt.Sprintf("sistema %d", i), Address: "x.exemplo.local:1", UpdatedAt: t0, UpdatedBy: "ana"})
	}
	if !errors.Is(err, ErrSystemsFull) || len(ler()) != MaxSystems {
		t.Errorf("cheio: %v, %d", err, len(ler()))
	}
}

func TestSistemasMemoria(t *testing.T) { testarSistemas(t, NewMemory()) }

func TestSistemasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarSistemas(t, st)
	r := Retention{History: 90 * 24 * time.Hour, Jobs: 100 * 24 * time.Hour}
	fim := time.Date(2026, 12, 23, 10, 40, 0, 0, time.UTC)
	if res, err := st.Prune(context.Background(), r, fim.Add(101*24*time.Hour), false); err != nil || res.Help != 1 {
		t.Errorf("retenção: %+v %v", res, err)
	}
}
