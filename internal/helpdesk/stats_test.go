package helpdesk

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestNumerosDoAtendimento(t *testing.T) {
	fuso := time.FixedZone("-3", -3*3600)
	// Segunda, 21/12/2026, 12h UTC = 9h no fuso.
	base := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	em := func(d time.Duration) *time.Time { x := base.Add(d); return &x }
	list := []Ticket{
		{ID: 1, Category: "impressora", State: protocol.HelpDone, Level: 1, CreatedAt: base, AssignedAt: em(10 * time.Minute), ClosedAt: em(time.Hour), ClosedBy: "bia", MachineID: "a"},
		{ID: 2, Category: "impressora", State: protocol.HelpDone, Level: 1, CreatedAt: base, AssignedAt: em(20 * time.Minute), ClosedAt: em(3 * time.Hour), ClosedBy: "caio", MachineID: "b"},
		{ID: 3, Category: "internet", State: protocol.HelpAttending, Level: 2, CreatedAt: base.Add(24 * time.Hour), AssignedAt: em(26 * time.Hour), MachineID: "a"},
		{ID: 4, Category: "internet", State: protocol.HelpCancelled, Level: 1, CreatedAt: base.Add(2 * time.Hour), ClosedAt: em(3 * time.Hour), ClosedBy: "a pessoa"},
		{ID: 5, Category: "outro", State: protocol.HelpNew, Level: 1, CreatedAt: base.Add(14 * time.Hour)}, // 23h de segunda no fuso
	}
	evs := []Event{{TicketID: 2, Kind: Escalate}, {TicketID: 2, Kind: Escalate}, {TicketID: 1, Kind: Unsolved}, {TicketID: 1, Kind: Reply}}
	s := Summarize(list, evs, func(t Ticket) string {
		if t.MachineID == "" {
			return ""
		}
		return "Prédio " + t.MachineID
	}, fuso)
	if s.N != 5 || s.Resolved != 2 || s.Canceled != 1 || s.Open != 2 || s.N2 != 2 || s.Returned != 1 || s.Taken != 3 || s.TakenInHour != 2 {
		t.Errorf("total: %+v", s)
	}
	// O meio de 10 min, 20 min e 2 h; e o de 1 h e 3 h. O encerrado pela pessoa não conta como resolvido.
	if s.ToTake != 20*time.Minute || s.ToResolve != 2*time.Hour {
		t.Errorf("tempos: %s %s", s.ToTake, s.ToResolve)
	}
	if len(s.Categories) != 3 || s.Categories[0].Key != "impressora" || s.Categories[0].ToResolve != 2*time.Hour || s.Categories[1].Key != "internet" || s.Categories[1].ToResolve != 0 {
		t.Errorf("assuntos: %+v", s.Categories)
	}
	if len(s.Places) != 2 || s.Places[0].Key != "Prédio a" || s.Places[0].N != 2 {
		t.Errorf("lugares: %+v", s.Places)
	}
	if len(s.Agents) != 2 || s.Agents[0].Key != "bia" || s.Agents[1].N2 != 1 {
		t.Errorf("quem resolveu (sem a pessoa que encerrou): %+v", s.Agents)
	}
	if s.Hours[9] != 3 || s.Hours[11] != 1 || s.Hours[23] != 1 || s.Weekdays[time.Monday] != 4 || s.Weekdays[time.Tuesday] != 1 {
		t.Errorf("quando: %v %v", s.Hours, s.Weekdays)
	}
	if de, ate, n := s.Peak(); de != 9 || ate != 12 || n != 4 {
		t.Errorf("pico: %d %d %d", de, ate, n)
	}
	// O pedido por telefone conta em tudo, menos na espera: quem atendeu a ligação já estava com ele.
	tel := Summarize(append(list, Ticket{ID: 6, Category: "outro", State: protocol.HelpAttending, Level: 1, CreatedAt: base, AssignedAt: em(0), OpenedBy: "bia"}), evs, func(Ticket) string { return "" }, fuso)
	if tel.N != 6 || tel.Phone != 1 || tel.Taken != 3 || tel.ToTake != s.ToTake {
		t.Errorf("por telefone: %+v", tel)
	}
	vazio := Summarize(nil, nil, func(Ticket) string { return "" }, fuso)
	if _, _, n := vazio.Peak(); n != 0 || vazio.N != 0 || vazio.ToTake != 0 || len(vazio.Categories) != 0 {
		t.Errorf("vazio: %+v", vazio)
	}
	for _, c := range [][3]int{{1, 3, 33}, {2, 3, 67}, {1, 2, 50}, {0, 0, 0}, {5, 5, 100}} {
		if got := Percent(c[0], c[1]); got != c[2] {
			t.Errorf("%v: %d", c, got)
		}
	}
}
