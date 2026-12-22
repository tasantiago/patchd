package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoAjuda interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	CreateHelpTicket(ctx context.Context, t helpdesk.Ticket) (int64, error)
	HelpTicket(ctx context.Context, id int64) (helpdesk.Ticket, []helpdesk.Event, bool, error)
	HelpEvents(ctx context.Context, ids []int64) ([]helpdesk.Event, error)
	HelpTickets(ctx context.Context, f HelpFilter) ([]helpdesk.Ticket, error)
	HelpCanned(ctx context.Context) ([]helpdesk.Canned, error)
	AddHelpCanned(ctx context.Context, c helpdesk.Canned, by string, at time.Time) (int64, error)
	DeleteHelpCanned(ctx context.Context, id int64) (bool, error)
	HelpEventsOf(ctx context.Context, kinds []string, since time.Time, limit int) ([]helpdesk.Event, error)
	SaveHelpTicket(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event) error
}

// O pedido nasce com o histórico; duas pessoas mexendo ao mesmo tempo: a segunda sabe; os
// filtros; a ordem.
func testarAjuda(t *testing.T, st contratoAjuda) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	if _, err := st.SaveInventory(ctx, "aj-a", protocol.InventoryReport{SchemaVersion: 1, Hash: "aj-a"}); err != nil {
		t.Fatal(err)
	}
	abre := func(maq, conta string, at time.Time) int64 {
		t.Helper()
		id, err := st.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: maq, Account: conta, Person: "Ana", Category: "internet", Text: "sem rede\x00\nnada abre", Contact: "ramal 1", CreatedAt: at})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := abre("aj-a", `EXEMPLO\ana`, agora.Add(-48*time.Hour)), abre("", `EXEMPLO\bia`, agora)
	x, evs, ok, err := st.HelpTicket(ctx, a)
	if err != nil || !ok || x.State != protocol.HelpNew || x.Level != 1 || x.Version != 1 || x.Text != "sem rede\uFFFD\nnada abre" || x.MachineID != "aj-a" || len(evs) != 1 ||
		evs[0].Kind != helpdesk.Opened || !evs[0].Public || !x.CreatedAt.Equal(agora.Add(-48*time.Hour)) {
		t.Fatalf("%+v %+v %v", x, evs, err)
	}
	n, ev, err := helpdesk.Apply(x, helpdesk.Take, "caio", "", agora)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHelpTicket(ctx, n, ev); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveHelpTicket(ctx, n, ev); !errors.Is(err, helpdesk.ErrConflict) {
		t.Errorf("a leitura velha: %v", err)
	}
	x, evs, _, _ = st.HelpTicket(ctx, a)
	if x.Assigned != "caio" || x.Version != 2 || x.AssignedAt == nil || !x.AssignedAt.Equal(agora) || len(evs) != 2 || evs[1].By != "caio" || evs[1].Public {
		t.Errorf("%+v %+v", x, evs)
	}
	n, ev, _ = helpdesk.Apply(x, helpdesk.Resolve, "caio", "cabo trocado", agora)
	if err := st.SaveHelpTicket(ctx, n, ev); err != nil {
		t.Fatal(err)
	}
	conta := func(f HelpFilter, quer ...int64) {
		t.Helper()
		l, err := st.HelpTickets(ctx, f)
		if err != nil || len(l) != len(quer) {
			t.Fatalf("%+v: %+v %v", f, l, err)
		}
		for i := range l {
			if l[i].ID != quer[i] {
				t.Errorf("%+v: %d", f, l[i].ID)
			}
		}
	}
	conta(HelpFilter{}, b, a)
	conta(HelpFilter{Open: true}, b)
	conta(HelpFilter{Closed: true}, a)
	conta(HelpFilter{Account: `exemplo\ANA`}, a)
	conta(HelpFilter{MachineID: "aj-a"}, a)
	conta(HelpFilter{Since: agora.Add(-time.Hour)}, b)
	conta(HelpFilter{Limit: 1}, b)
	if l, _ := st.HelpEvents(ctx, []int64{a, b}); len(l) != 4 || l[3].Text != "cabo trocado" || !l[3].Public {
		t.Errorf("histórico: %+v", l)
	}
	x, _, _, _ = st.HelpTicket(ctx, b)
	n, ev, _ = helpdesk.AnswerByUser(x, "é a do corredor", agora.Add(time.Second))
	if err := st.SaveHelpTicket(ctx, n, ev); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		tipos []string
		desde time.Time
		quer  int
	}{
		{[]string{helpdesk.Answer, helpdesk.Unsolved}, agora, 1}, {[]string{helpdesk.Answer}, agora.Add(2 * time.Second), 0},
		{[]string{helpdesk.Opened}, agora.Add(-72 * time.Hour), 2}, {[]string{helpdesk.Escalate}, time.Time{}, 0},
	} {
		if l, err := st.HelpEventsOf(ctx, c.tipos, c.desde, 0); err != nil || len(l) != c.quer {
			t.Errorf("%v desde %v: %+v %v", c.tipos, c.desde, l, err)
		}
	}
	if l, _ := st.HelpEventsOf(ctx, []string{helpdesk.Opened}, time.Time{}, 1); len(l) != 1 || l[0].TicketID != a || l[0].Text != "" {
		t.Errorf("limite e ordem: %+v", l)
	}
	c1, err := st.AddHelpCanned(ctx, helpdesk.Canned{Title: "senha", Text: "Olá,\x00 {nome}"}, "ana", agora)
	if _, err2 := st.AddHelpCanned(ctx, helpdesk.Canned{Title: "SENHA", Text: "outra"}, "ana", agora); err != nil || !errors.Is(err2, ErrCannedExists) {
		t.Errorf("título repetido: %v %v", err, err2)
	}
	if _, err := st.AddHelpCanned(ctx, helpdesk.Canned{Title: "Impressora", Text: "x"}, "ana", agora); err != nil {
		t.Fatal(err)
	}
	if l, err := st.HelpCanned(ctx); err != nil || len(l) != 2 || l[0].Title != "Impressora" || l[1].Text != "Olá,\uFFFD {nome}" || l[1].ID != c1 {
		t.Errorf("respostas: %+v %v", l, err)
	}
	if ok, _ := st.DeleteHelpCanned(ctx, c1); !ok {
		t.Error("apagar")
	}
	if ok, _ := st.DeleteHelpCanned(ctx, c1); ok {
		t.Error("de novo")
	}
	if _, _, ok, err := st.HelpTicket(ctx, 9999); ok || err != nil {
		t.Error("inexistente", err)
	}
}

func TestAjudaMemoria(t *testing.T) { testarAjuda(t, NewMemory()) }

func TestAjudaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarAjuda(t, NewPostgres(pool))
}
