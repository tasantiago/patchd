// Package helpdesk tem as regras do atendimento (docs/pedir-ajuda.md): o que cada ação faz com o
// pedido de ajuda, quando ela vale e o que a pessoa vê. Sem banco e sem tela: o painel e o robô
// usam as mesmas regras.
package helpdesk

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Ticket é um pedido de ajuda.
type Ticket struct {
	ID         int64
	MachineID  string // vazio: o registro da máquina foi apagado
	Account    string
	Person     string // o nome de quem pediu, se conhecido
	Category   string
	Text       string
	Contact    string
	State      string // protocol.HelpNew...
	Level      int    // 1: N1; 2: N2
	Assigned   string // quem da TI está com ele
	CreatedAt  time.Time
	UpdatedAt  time.Time
	AssignedAt *time.Time // a primeira vez que alguém assumiu
	ClosedAt   *time.Time
	ClosedBy   string
	Version    int        // sobe a cada mudança; a gravação confere
	OpenedBy   string     // quem da TI abriu por quem ligou; vazio: a própria pessoa
	ReturnAt   *time.Time // o retorno combinado (callback.go); nil: não há
	Rating     string     // o que a pessoa achou: protocol.HelpGood, HelpBad ou vazio (rating.go)
}

// Event é uma linha do histórico.
type Event struct {
	ID       int64
	TicketID int64
	At       time.Time
	By       string
	Kind     string
	Text     string
	Public   bool // a pessoa vê na Central
}

// As ações da TI.
const (
	Take     = "assumir"
	Release  = "largar"     // volta para a fila
	Reply    = "responder"  // a pessoa vê
	Note     = "nota"       // só a TI vê
	Escalate = "encaminhar" // para o N2, com o que já foi feito
	Return   = "devolver"   // do N2 para o N1
	Resolve  = "resolver"
	Reopen   = "reabrir"
)

// Do sistema e de quem pediu.
const (
	Opened    = "aberto"
	Phoned    = "aberto-telefone" // quem da TI abriu por quem ligou
	Cancel    = "cancelado"
	Diagnosis = "diagnostico"
	Answer    = "pessoa"       // quem pediu respondeu
	Photo     = "foto"         // quem pediu mandou uma foto da tela
	Unsolved  = "nao-resolveu" // o pedido encerrado voltou: a pessoa diz que não resolveu
)

// Actions: as ações da TI, com o que a tela diz e se o texto é obrigatório.
var Actions = []struct {
	ID, Label, Past string
	Text, Public    bool
}{
	{Take, "Assumir", "assumiu", false, false},
	{Reply, "Responder à pessoa", "respondeu", true, true},
	{Note, "Anotar para a equipe", "anotou", true, false},
	{Escalate, "Encaminhar ao N2", "encaminhou ao N2", true, false},
	{Return, "Devolver ao N1", "devolveu ao N1", true, false},
	{Release, "Devolver à fila", "devolveu à fila", false, false},
	{Resolve, "Resolver", "resolveu", true, true},
	{Reopen, "Reabrir", "reabriu", true, true},
}

// Past: a linha do histórico ("respondeu").
func Past(kind string) string {
	switch kind {
	case Opened:
		return "pediu ajuda"
	case Phoned:
		return "abriu o pedido por telefone"
	case Callback:
		return "combinou o retorno"
	case Rated:
		return "avaliou o atendimento"
	case Handover:
		return "passou o pedido"
	case Cancel:
		return "encerrou: já resolveu"
	case Diagnosis:
		return "diagnóstico automático"
	case Answer:
		return "respondeu"
	case Photo:
		return "mandou uma foto da tela"
	case Unsolved:
		return "disse que não resolveu"
	}
	for _, a := range Actions {
		if a.ID == kind {
			return a.Past
		}
	}
	return kind
}

// ErrConflict: outra pessoa mexeu no pedido entre a leitura e a gravação.
var ErrConflict = errors.New("o pedido mudou enquanto você respondia: confira e tente de novo")

// Can diz se a ação vale agora.
func Can(t Ticket, action string) bool {
	open := protocol.HelpOpen(t.State)
	switch action {
	case Take:
		return open
	case Reply, Note, Resolve:
		return open
	case Release:
		return t.State == protocol.HelpAttending
	case Escalate:
		return open && t.Level < 2
	case Return:
		return open && t.Level == 2
	case Reopen:
		return t.State == protocol.HelpDone || t.State == protocol.HelpCancelled
	}
	return false
}

// Apply faz a ação de by: devolve o pedido mudado e a linha do histórico. O erro é para mostrar.
func Apply(t Ticket, action, by, text string, now time.Time) (Ticket, Event, error) {
	text = protocol.CleanText(text)
	now = now.UTC()
	i := -1
	for n, a := range Actions {
		if a.ID == action {
			i = n
		}
	}
	if i < 0 {
		return t, Event{}, fmt.Errorf("ação desconhecida: %q", action)
	}
	def := Actions[i]
	if !Can(t, action) {
		return t, Event{}, fmt.Errorf("não dá para %s: o pedido está %s", strings.ToLower(def.Label), StateLabel(t.State))
	}
	if action == Take && t.State == protocol.HelpAttending && strings.EqualFold(t.Assigned, by) {
		return t, Event{}, errors.New("o pedido já está com você")
	}
	least := 0
	if def.Text {
		least = 2
	}
	if err := protocol.CheckSuggestionText(text, least, protocol.MaxHelpNote, true); err != nil {
		if def.Text && text == "" {
			return t, Event{}, errors.New("escreva o texto")
		}
		return t, Event{}, fmt.Errorf("texto: %w", err)
	}
	take := func() {
		t.State, t.Assigned = protocol.HelpAttending, by
		if t.AssignedAt == nil {
			t.AssignedAt = &now
		}
	}
	switch action {
	case Take:
		take()
	case Reply:
		if t.State == protocol.HelpNew { // quem responde assume
			take()
		}
	case Release:
		t.State, t.Assigned = protocol.HelpNew, ""
	case Escalate:
		t.Level, t.State, t.Assigned = 2, protocol.HelpNew, ""
	case Return:
		t.Level, t.State, t.Assigned = 1, protocol.HelpNew, ""
	case Resolve:
		if t.AssignedAt == nil {
			t.AssignedAt = &now
		}
		if t.Assigned == "" {
			t.Assigned = by
		}
		t.State, t.ClosedAt, t.ClosedBy = protocol.HelpDone, &now, by
	case Reopen:
		t.ClosedAt, t.ClosedBy, t.Rating = nil, "", ""
		take()
	}
	t.afterAction(action, now)
	t.UpdatedAt = now
	return t, Event{TicketID: t.ID, At: now, By: by, Kind: action, Text: text, Public: def.Public}, nil
}

// CancelByUser: quem pediu diz que já resolveu.
func CancelByUser(t Ticket, now time.Time) (Ticket, Event, error) {
	if !protocol.HelpOpen(t.State) {
		return t, Event{}, errors.New("este pedido já foi encerrado")
	}
	now = now.UTC()
	t.State, t.ClosedAt, t.ClosedBy, t.UpdatedAt = protocol.HelpCancelled, &now, t.Account, now
	t.ReturnAt = nil
	return t, Event{TicketID: t.ID, At: now, By: t.Account, Kind: Cancel, Public: true}, nil
}

// FromUser: a linha do histórico é de quem pediu.
func FromUser(kind string) bool {
	return kind == Opened || kind == Cancel || kind == Answer || kind == Photo || kind == Unsolved || kind == Rated
}

// UserCanAnswer: quem pediu ainda pode escrever: o pedido está aberto, ou encerrou há pouco.
func UserCanAnswer(t Ticket, now time.Time) bool {
	return protocol.HelpOpen(t.State) || t.ClosedAt != nil && now.Sub(*t.ClosedAt) < protocol.HelpReopenDays*24*time.Hour
}

// AnswerByUser: a mensagem de quem pediu. No pedido encerrado, é "não resolveu": ele volta para
// quem estava com ele (sem ninguém, para a fila).
func AnswerByUser(t Ticket, text string, now time.Time) (Ticket, Event, error) {
	text = protocol.CleanText(text)
	if err := protocol.CheckSuggestionText(text, protocol.MinHelpAnswer, protocol.MaxHelpText, true); err != nil {
		return t, Event{}, fmt.Errorf("a resposta: %w", err)
	}
	if !UserCanAnswer(t, now) {
		return t, Event{}, fmt.Errorf("este pedido foi encerrado há mais de %d dias: abra um novo", protocol.HelpReopenDays)
	}
	now = now.UTC()
	kind := Answer
	if !protocol.HelpOpen(t.State) {
		kind, t.State = Unsolved, protocol.HelpAttending
		if t.Assigned == "" {
			t.State = protocol.HelpNew
		}
		t.ClosedAt, t.ClosedBy, t.Rating = nil, "", "" // a avaliação era do atendimento que não resolveu
	}
	t.UpdatedAt = now
	return t, Event{TicketID: t.ID, At: now, By: t.Account, Kind: kind, Text: text, Public: true}, nil
}

// Screenshot é a foto da tela de um pedido. JPEG só vem na leitura de uma foto.
type Screenshot struct {
	ID   int64
	At   time.Time
	W, H int
	JPEG []byte
}

// PhotoByUser: a foto de quem pediu, com have fotos já no pedido.
func PhotoByUser(t Ticket, have int, now time.Time) (Ticket, Event, error) {
	switch {
	case !protocol.HelpOpen(t.State):
		return t, Event{}, errors.New("este pedido já foi encerrado")
	case have >= protocol.MaxHelpPhotos:
		return t, Event{}, fmt.Errorf("este pedido já tem %d fotos", have)
	}
	now = now.UTC()
	t.UpdatedAt = now
	return t, Event{TicketID: t.ID, At: now, By: t.Account, Kind: Photo, Text: "Foto da tela", Public: true}, nil
}

// Answered: a última mensagem é de quem pediu, e a TI ainda não respondeu (evs em ordem, de um
// pedido só).
func Answered(evs []Event) bool {
	for i := len(evs) - 1; i >= 0; i-- {
		switch e := evs[i]; {
		case e.Kind == Answer || e.Kind == Photo || e.Kind == Unsolved:
			return true
		case e.Public:
			return false
		}
	}
	return false
}

// StateLabel: o estado para a tela.
func StateLabel(s string) string {
	switch s {
	case protocol.HelpNew:
		return "esperando a TI"
	case protocol.HelpAttending:
		return "em atendimento"
	case protocol.HelpDone:
		return "resolvido"
	case protocol.HelpCancelled:
		return "encerrado por quem pediu"
	}
	return s
}
