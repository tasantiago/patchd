package helpdesk

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Passar o pedido a um colega (docs/pedir-ajuda.md): fim do turno, férias, ou quem conhece melhor o caso.

// Handover é a linha do histórico; só a TI vê o texto.
const Handover = "passar"

func handoverHead(to string) string { return "Para " + to + "." }

// HandedTo: a linha diz que o pedido foi passado a to.
func HandedTo(e Event, to string) bool {
	head := handoverHead(to)
	return e.Kind == Handover && to != "" && (e.Text == head || strings.HasPrefix(e.Text, head+"\n"))
}

// Pass entrega o pedido a to, com o que ele precisa saber. O retorno combinado vai junto: quem recebe é que
// será lembrado.
func Pass(t Ticket, by, to, text string, now time.Time) (Ticket, Event, error) {
	now, text = now.UTC(), protocol.CleanText(text)
	switch {
	case !protocol.HelpOpen(t.State):
		return t, Event{}, fmt.Errorf("não dá para passar: o pedido está %s", StateLabel(t.State))
	case to == "":
		return t, Event{}, errors.New("escolha para quem passar")
	case strings.EqualFold(to, t.Assigned):
		return t, Event{}, errors.New("o pedido já está com " + t.Assigned)
	case strings.EqualFold(to, by):
		return t, Event{}, errors.New("para ficar com o pedido, use Assumir")
	}
	if err := protocol.CheckSuggestionText(text, 0, protocol.MaxHelpNote-200, true); err != nil {
		return t, Event{}, fmt.Errorf("texto: %w", err)
	}
	t.State, t.Assigned, t.UpdatedAt = protocol.HelpAttending, to, now
	if t.AssignedAt == nil {
		t.AssignedAt = &now
	}
	return t, Event{TicketID: t.ID, At: now, By: by, Kind: Handover, Text: strings.TrimSpace(handoverHead(to) + "\n" + text)}, nil
}
