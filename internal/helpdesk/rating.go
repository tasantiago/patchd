package helpdesk

import (
	"errors"
	"fmt"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Rated: a linha do histórico da avaliação. Só a TI a lê; a pessoa já sabe o que escreveu.
const Rated = "avaliou"

// CanRate: o pedido foi resolvido há pouco, e a pessoa ainda não disse o que achou.
func CanRate(t Ticket, now time.Time) bool {
	return t.State == protocol.HelpDone && t.Rating == "" && t.Account != "" && UserCanAnswer(t, now)
}

// RateByUser: o que quem pediu achou do atendimento, uma vez só.
func RateByUser(t Ticket, rating, text string, now time.Time) (Ticket, Event, error) {
	text = protocol.CleanText(text)
	switch {
	case rating != protocol.HelpGood && rating != protocol.HelpBad:
		return t, Event{}, errors.New("avaliação desconhecida")
	case t.Rating != "":
		return t, Event{}, errors.New("você já avaliou este atendimento. Obrigado")
	case !CanRate(t, now):
		return t, Event{}, errors.New("este pedido não pode mais ser avaliado")
	}
	if err := protocol.CheckSuggestionText(text, 0, protocol.MaxHelpText, true); err != nil {
		return t, Event{}, fmt.Errorf("o comentário: %w", err)
	}
	now = now.UTC()
	t.Rating = rating // a hora da mudança fica a do encerramento: avaliar não mexe no pedido
	said := "👍 bom"
	if rating == protocol.HelpBad {
		said = "👎 podia ser melhor"
	}
	if text != "" {
		said += "\n" + text
	}
	return t, Event{TicketID: t.ID, At: now, By: t.Account, Kind: Rated, Text: said}, nil
}
