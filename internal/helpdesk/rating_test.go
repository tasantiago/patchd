package helpdesk

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestAvaliacao(t *testing.T) {
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ontem, faz8 := agora.AddDate(0, 0, -1), agora.AddDate(0, 0, -8)
	x := Ticket{ID: 1, Account: `EXEMPLO\ana`, State: protocol.HelpDone, ClosedAt: &ontem, UpdatedAt: ontem}
	n, ev, err := RateByUser(x, protocol.HelpBad, " demorou\r\nmuito ", agora)
	if err != nil || n.Rating != "ruim" || ev.Text != "👎 podia ser melhor\ndemorou\nmuito" || ev.Public || ev.Kind != Rated || !n.UpdatedAt.Equal(ontem) {
		t.Fatalf("%+v %+v %v", n, ev, err)
	}
	velho, aberto := x, x
	velho.ClosedAt, aberto.State = &faz8, protocol.HelpAttending
	for nome, c := range map[string]struct {
		t    Ticket
		nota string
	}{"duas vezes": {n, "bom"}, "aberto": {aberto, "bom"}, "antigo": {velho, "bom"}, "nota inventada": {x, "10"}, "por telefone, sem conta": {Ticket{State: protocol.HelpDone, ClosedAt: &ontem}, "bom"}} {
		if _, _, err := RateByUser(c.t, c.nota, "", agora); err == nil {
			t.Errorf("%s: aceitou", nome)
		}
	}
	// "Não resolveu" desfaz a avaliação; a TI reabrir, também.
	if v, _, err := AnswerByUser(n, "voltou a falhar", agora); err != nil || v.Rating != "" {
		t.Errorf("%+v %v", v, err)
	}
	if v, _, err := Apply(n, Reopen, "bia", "vou ver", agora); err != nil || v.Rating != "" {
		t.Errorf("%+v %v", v, err)
	}
	s := Summarize([]Ticket{n, {State: protocol.HelpDone, Rating: "bom"}, {State: protocol.HelpDone, Rating: "bom"}, {State: protocol.HelpNew}}, nil, func(Ticket) string { return "" }, time.UTC)
	if s.Rated != 3 || s.Good != 2 {
		t.Errorf("%+v", s)
	}
}
