package alerts

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/uptime"
)

func TestSistemasPorEmail(t *testing.T) {
	ctx := context.Background()
	st := store.NewMemory()
	agora := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	c := &caixa{}
	w := &Watcher{Store: st, Mail: c, Kinds: []string{KindSystems}, PublicURL: "https://patchd.exemplo.local", Now: func() time.Time { return agora }}
	for _, n := range []string{"Processo", "Correio"} {
		if _, err := st.SaveSystem(ctx, store.System{Name: n, Address: n + ".exemplo.local:443", UpdatedAt: agora, UpdatedBy: "ana"}); err != nil {
			t.Fatal(err)
		}
	}
	muda := func(id int64, nome string, s uptime.State, m uptime.Change) {
		if err := st.SaveSystemChecks(ctx, []store.SystemCheck{{ID: id, Address: nome + ".exemplo.local:443", State: s, Change: m}}); err != nil {
			t.Fatal(err)
		}
	}
	passa := func() []string {
		t.Helper()
		antes := len(c.msgs)
		if _, err := w.Step(ctx); err != nil {
			t.Fatal(err)
		}
		return c.msgs[antes:]
	}
	if m := passa(); len(m) != 0 {
		t.Fatalf("nada caiu: %q", m)
	}
	muda(1, "Processo", uptime.State{Status: uptime.Down, Since: agora.Add(-time.Minute), Reason: "recusou\na conexão"}, uptime.Fell)
	m := passa()
	if len(m) != 1 || !strings.Contains(m[0], "🔴 Processo está fora do ar") || !strings.Contains(m[0], "recusou a conexão") || !strings.Contains(m[0], "https://patchd.exemplo.local/painel/sistemas") {
		t.Errorf("queda: %q", m)
	}
	if m := passa(); len(m) != 0 {
		t.Errorf("uma vez só: %q", m)
	}
	// O que caiu e voltou entre duas passadas sai já com a duração.
	agora = agora.Add(20 * time.Minute)
	muda(1, "Processo", uptime.State{Status: uptime.Up, Since: agora.Add(-time.Minute)}, uptime.Back)
	muda(2, "Correio", uptime.State{Status: uptime.Down, Since: agora.Add(-4 * time.Minute), Reason: "não respondeu"}, uptime.Fell)
	muda(2, "Correio", uptime.State{Status: uptime.Up, Since: agora.Add(-time.Minute)}, uptime.Back)
	m = passa()
	if len(m) != 1 || !strings.Contains(m[0], "🟢 2 sistema(s) de volta") || !strings.Contains(m[0], "Processo · voltou em 23/12 10:19 UTC, depois de 20 min") || !strings.Contains(m[0], "Correio · voltou em 23/12 10:19 UTC, depois de 3 min") {
		t.Errorf("volta: %q", m)
	}
	if m := passa(); len(m) != 0 {
		t.Errorf("de novo: %q", m)
	}
}
