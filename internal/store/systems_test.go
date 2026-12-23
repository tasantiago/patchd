package store

import (
	"context"
	"errors"
	"fmt"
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
