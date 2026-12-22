package helpdesk

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestCaminhoDoAtendimento(t *testing.T) {
	agora := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	p := Ticket{ID: 7, Account: `EXEMPLO\ana.souza`, State: protocol.HelpNew, Level: 1, CreatedAt: agora}
	faz := func(acao, quem, texto string) Event {
		t.Helper()
		agora = agora.Add(time.Minute)
		n, ev, err := Apply(p, acao, quem, texto, agora)
		if err != nil {
			t.Fatalf("%s: %v", acao, err)
		}
		if ev.TicketID != 7 || ev.By != quem || ev.Kind != acao || !ev.At.Equal(agora) || !n.UpdatedAt.Equal(agora) {
			t.Errorf("%s: %+v", acao, ev)
		}
		p = n
		return ev
	}
	nao := func(acao, quem, texto, quer string) {
		t.Helper()
		n, _, err := Apply(p, acao, quem, texto, agora)
		if err == nil || !strings.Contains(err.Error(), quer) || n != p {
			t.Errorf("%s: %v", acao, err)
		}
	}
	nao(Reply, "bia", "", "escreva o texto")
	nao(Reopen, "bia", "x y", "esperando a TI")
	nao(Release, "bia", "", "não dá para")
	nao(Return, "bia", "ok ok", "não dá para")
	nao("apagar", "bia", "", "desconhecida")
	nao(Note, "bia", strings.Repeat("a", protocol.MaxHelpNote+1), "use até")

	// Quem responde assume, e a pessoa vê a resposta; a nota, não.
	if ev := faz(Reply, "bia", " Vou olhar\r\nagora "); !ev.Public || ev.Text != "Vou olhar\nagora" || p.State != protocol.HelpAttending || p.Assigned != "bia" || p.AssignedAt == nil {
		t.Errorf("%+v %+v", p, ev)
	}
	primeira := *p.AssignedAt
	nao(Take, "BIA", "", "já está com você")
	if faz(Take, "caio", ""); p.Assigned != "caio" || !p.AssignedAt.Equal(primeira) {
		t.Errorf("assumir de outra pessoa: %+v", p)
	}
	if ev := faz(Escalate, "caio", "já troquei o cabo"); ev.Public || p.Level != 2 || p.State != protocol.HelpNew || p.Assigned != "" {
		t.Errorf("N2: %+v", p)
	}
	nao(Escalate, "caio", "de novo", "não dá para")
	faz(Return, "dora", "é do N1")
	faz(Take, "bia", "")
	faz(Release, "bia", "")
	if ev := faz(Resolve, "bia", "Troquei o cabo."); !ev.Public || p.State != protocol.HelpDone || p.ClosedBy != "bia" || p.Assigned != "bia" || p.ClosedAt == nil {
		t.Errorf("resolver: %+v", p)
	}
	nao(Reply, "bia", "mais", "resolvido")
	if faz(Reopen, "caio", "voltou"); p.State != protocol.HelpAttending || p.ClosedAt != nil || p.ClosedBy != "" || p.Assigned != "caio" {
		t.Errorf("reabrir: %+v", p)
	}
	n, ev, err := CancelByUser(p, agora)
	if err != nil || n.State != protocol.HelpCancelled || ev.By != p.Account || !ev.Public {
		t.Errorf("%+v %v", n, err)
	}
	if _, _, err := CancelByUser(n, agora); err == nil {
		t.Error("encerrar de novo")
	}
}

func TestRotulos(t *testing.T) {
	for _, a := range Actions {
		if Past(a.ID) == a.ID || a.Label == "" {
			t.Errorf("%s sem rótulo", a.ID)
		}
	}
	for _, s := range []string{protocol.HelpNew, protocol.HelpAttending, protocol.HelpDone, protocol.HelpCancelled} {
		if StateLabel(s) == s && s != protocol.HelpDone {
			t.Errorf("%s sem rótulo", s)
		}
	}
	for _, k := range []string{Opened, Cancel, Diagnosis, Answer, Unsolved} {
		if Past(k) == k {
			t.Errorf("%s sem rótulo", k)
		}
	}
}

// Quem pediu responde: aberto, o pedido fica com quem está; encerrado há pouco, volta (para quem
// resolveu, ou para a fila); encerrado há muito, não.
func TestRespostaDeQuemPediu(t *testing.T) {
	agora := time.Date(2026, 12, 22, 9, 0, 0, 0, time.UTC)
	p := Ticket{ID: 1, Account: `EXEMPLO\ana`, State: protocol.HelpNew, Level: 1}
	n, ev, err := AnswerByUser(p, " é a do\r\ncorredor ", agora)
	if err != nil || n.State != protocol.HelpNew || ev.Kind != Answer || !ev.Public || ev.By != p.Account || ev.Text != "é a do\ncorredor" || !n.UpdatedAt.Equal(agora) {
		t.Fatalf("%+v %+v %v", n, ev, err)
	}
	for _, ruim := range []string{"", ".", strings.Repeat("a", protocol.MaxHelpText+1)} {
		if _, _, err := AnswerByUser(p, ruim, agora); err == nil {
			t.Errorf("aceitou %d letras", len(ruim))
		}
	}
	fechado := func(estado, com string, ha time.Duration) Ticket {
		at := agora.Add(-ha)
		return Ticket{ID: 1, Account: "ana", State: estado, Assigned: com, ClosedAt: &at, ClosedBy: "x"}
	}
	const semana = protocol.HelpReopenDays * 24 * time.Hour
	for _, c := range []struct {
		p    Ticket
		quer string
	}{
		{fechado(protocol.HelpDone, "bia", time.Hour), protocol.HelpAttending},
		{fechado(protocol.HelpCancelled, "", semana-time.Second), protocol.HelpNew},
		{fechado(protocol.HelpDone, "bia", semana), ""},
	} {
		n, ev, err := AnswerByUser(c.p, "voltou", agora)
		if c.quer == "" {
			if err == nil || !strings.Contains(err.Error(), "abra um novo") || UserCanAnswer(c.p, agora) {
				t.Errorf("velho: %v", err)
			}
			continue
		}
		if err != nil || n.State != c.quer || n.ClosedAt != nil || n.ClosedBy != "" || n.Assigned != c.p.Assigned || ev.Kind != Unsolved {
			t.Errorf("%+v: %+v %+v %v", c.p, n, ev, err)
		}
	}
	for _, c := range []struct {
		kinds []string
		quer  bool
	}{
		{nil, false},
		{[]string{Opened}, false},
		{[]string{Opened, Reply, Answer}, true},
		{[]string{Opened, Answer, Take, Note}, true}, // assumir e anotar não respondem à pessoa
		{[]string{Opened, Answer, Reply, Note}, false},
		{[]string{Opened, Resolve, Unsolved}, true},
	} {
		var evs []Event
		for _, k := range c.kinds {
			evs = append(evs, Event{Kind: k, Public: k == Opened || k == Reply || k == Resolve || k == Answer || k == Unsolved})
		}
		if got := Answered(evs); got != c.quer {
			t.Errorf("%v: %v", c.kinds, got)
		}
	}
}
