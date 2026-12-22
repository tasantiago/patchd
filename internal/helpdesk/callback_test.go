package helpdesk

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestRetornoCombinado(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	novo := Ticket{ID: 1, State: protocol.HelpNew, Level: 1}
	x, ev, err := Schedule(novo, "bia", agora.Add(2*time.Hour), "hoje às 14:00", " ligo no ramal 12 ", agora)
	if err != nil || x.State != protocol.HelpAttending || x.Assigned != "bia" || x.AssignedAt == nil || x.ReturnAt == nil || ev.Kind != Callback || !ev.Public ||
		ev.Text != "Retorno combinado para hoje às 14:00.\nligo no ramal 12" {
		t.Fatalf("%+v %+v %v", x, ev, err)
	}
	if !Waits(x, agora) || Due(x, agora) || Waits(x, agora.Add(2*time.Hour)) || !Due(x, agora.Add(2*time.Hour)) {
		t.Error("a hora")
	}
	depois := agora.Add(3 * time.Hour)
	for _, c := range []struct {
		acao  string
		em    time.Time
		marca bool
	}{{Note, agora, true}, {Reply, agora, true}, {Note, depois, true}, {Reply, depois, false}, {Escalate, agora, false}, {Release, agora, false}, {Resolve, agora, false}} {
		n, _, err := Apply(x, c.acao, "bia", "texto bom", c.em)
		if err != nil || (n.ReturnAt != nil) != c.marca {
			t.Errorf("%s: %v %v", c.acao, n.ReturnAt, err)
		}
	}
	if n, _, _ := Apply(x, Take, "caio", "", agora); n.ReturnAt == nil {
		t.Error("quem assume herda o combinado")
	}
	if n, _, _ := CancelByUser(x, agora); n.ReturnAt != nil {
		t.Error("encerrado não tem retorno")
	}
	if n, ev, err := Schedule(x, "bia", time.Time{}, "", "", agora); err != nil || n.ReturnAt != nil || ev.Text != "Retorno desmarcado." {
		t.Errorf("desmarcar: %+v %v", n, err)
	}
	fechado := x
	fechado.State = protocol.HelpDone
	for nome, f := range map[string]func() error{
		"passado": func() error { _, _, err := Schedule(novo, "bia", agora.Add(-time.Hour), "", "", agora); return err },
		"longe": func() error {
			_, _, err := Schedule(novo, "bia", agora.Add(61*24*time.Hour), "", "", agora)
			return err
		},
		"sem o que": func() error { _, _, err := Schedule(novo, "bia", time.Time{}, "", "", agora); return err },
		"encerrado": func() error { _, _, err := Schedule(fechado, "bia", agora.Add(time.Hour), "", "", agora); return err },
		"texto de mais": func() error {
			_, _, err := Schedule(novo, "bia", agora.Add(time.Hour), "", strings.Repeat("a", protocol.MaxHelpNote), agora)
			return err
		},
	} {
		if f() == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
}
