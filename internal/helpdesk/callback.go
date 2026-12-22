package helpdesk

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O retorno combinado (docs/pedir-ajuda.md): "ligo amanhã às 9h" deixa de depender da memória de quem
// atende.

const (
	Callback    = "retorno" // a linha do histórico; a pessoa vê
	MaxCallback = 60 * 24 * time.Hour
)

// Due: chegou a hora do retorno.
func Due(t Ticket, now time.Time) bool {
	return protocol.HelpOpen(t.State) && t.ReturnAt != nil && !now.Before(*t.ReturnAt)
}

// Waits: há um retorno marcado para depois; até lá, o pedido não pede nada de ninguém.
func Waits(t Ticket, now time.Time) bool {
	return protocol.HelpOpen(t.State) && t.ReturnAt != nil && now.Before(*t.ReturnAt)
}

// Schedule marca o retorno; at zero desmarca. O pedido fica com quem combinou. when: a hora como a pessoa a
// lê.
func Schedule(t Ticket, by string, at time.Time, when, text string, now time.Time) (Ticket, Event, error) {
	now, text = now.UTC(), protocol.CleanText(text)
	switch {
	case !protocol.HelpOpen(t.State):
		return t, Event{}, fmt.Errorf("não dá para combinar retorno: o pedido está %s", StateLabel(t.State))
	case at.IsZero() && t.ReturnAt == nil:
		return t, Event{}, errors.New("não há retorno marcado")
	case !at.IsZero() && at.Before(now.Add(time.Minute)):
		return t, Event{}, errors.New("a hora do retorno já passou")
	case at.Sub(now) > MaxCallback:
		return t, Event{}, fmt.Errorf("o retorno pode ser marcado para até %d dias", MaxCallback/(24*time.Hour))
	}
	if err := protocol.CheckSuggestionText(text, 0, protocol.MaxHelpNote-200, true); err != nil {
		return t, Event{}, fmt.Errorf("texto: %w", err)
	}
	said := "Retorno desmarcado."
	t.ReturnAt = nil
	if !at.IsZero() {
		at = at.UTC()
		t.ReturnAt, said = &at, "Retorno combinado para "+when+"."
	}
	t.State, t.Assigned, t.UpdatedAt = protocol.HelpAttending, by, now
	if t.AssignedAt == nil {
		t.AssignedAt = &now
	}
	return t, Event{TicketID: t.ID, At: now, By: by, Kind: Callback, Text: strings.TrimSpace(said + "\n" + text), Public: true}, nil
}

// afterAction: o que a ação faz com o retorno marcado. Assumir e anotar não mexem nele; responder depois da
// hora é o próprio retorno; o resto muda o pedido de mãos ou o encerra.
func (t *Ticket) afterAction(action string, now time.Time) {
	switch action {
	case Take, Note:
	case Reply:
		if Due(*t, now) {
			t.ReturnAt = nil
		}
	default:
		t.ReturnAt = nil
	}
}
