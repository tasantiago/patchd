package helpdesk

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestPassarOPedido(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	volta := agora.Add(time.Hour)
	meu := Ticket{ID: 1, State: protocol.HelpAttending, Level: 2, Assigned: "bia", ReturnAt: &volta}
	x, ev, err := Pass(meu, "bia", "caio.reis", " saio às 17h ", agora)
	if err != nil || x.Assigned != "caio.reis" || x.State != protocol.HelpAttending || x.Level != 2 || x.AssignedAt == nil || x.ReturnAt == nil || !x.UpdatedAt.Equal(agora) {
		t.Fatalf("%+v %v", x, err)
	}
	if ev.Kind != Handover || ev.Public || ev.By != "bia" || ev.Text != "Para caio.reis.\nsaio às 17h" || Past(ev.Kind) != "passou o pedido" {
		t.Errorf("%+v", ev)
	}
	if !HandedTo(ev, "caio.reis") || HandedTo(ev, "caio") || HandedTo(ev, "") || HandedTo(Event{Kind: Note, Text: ev.Text}, "caio.reis") {
		t.Error("para quem foi")
	}
	if n, ev, err := Pass(Ticket{ID: 2, State: protocol.HelpNew}, "bia", "caio", "", agora); err != nil || n.State != protocol.HelpAttending || ev.Text != "Para caio." || !HandedTo(ev, "caio") {
		t.Errorf("o da fila também se passa: %+v %v", n, err)
	}
	for nome, c := range map[string]struct {
		t        Ticket
		to, text string
	}{
		"encerrado":    {Ticket{State: protocol.HelpDone}, "caio", ""},
		"ninguém":      {meu, "", ""},
		"já com ele":   {Ticket{State: protocol.HelpAttending, Assigned: "Caio"}, "caio", ""},
		"a si mesmo":   {Ticket{State: protocol.HelpAttending, Assigned: "ana"}, "BIA", ""},
		"texto grande": {meu, "caio", strings.Repeat("a", protocol.MaxHelpNote)},
	} {
		if n, ev, err := Pass(c.t, "bia", c.to, c.text, agora); err == nil || n.Assigned != c.t.Assigned || ev.Kind != "" {
			t.Errorf("%s: %+v %v", nome, n, err)
		}
	}
}
