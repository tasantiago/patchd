package protocol

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Pedir ajuda (docs/pedir-ajuda.md): quem usa o computador abre um atendimento pela Central, sem
// saber dizer o nome da máquina, o IP nem a versão: o servidor já sabe. Quem pede vem do token
// de quem chamou o agente, como no pedido de programa.
const (
	SelfServiceHelpPath      = "/api/v1/agent/selfservice/help"
	SelfServiceHelpClosePath = "/api/v1/agent/selfservice/help/close"
	MinHelpText              = 5
	MaxHelpText              = 1000 // o que está acontecendo
	MaxHelpContact           = 60   // ramal ou outro jeito de falar com a pessoa
	MaxHelpNote              = 1000 // o que a TI escreve
	MaxHelpShown             = 10
	MaxOpenHelp              = 3 // abertos por pessoa
	MaxOpenHelpPerMachine    = 6 // e por máquina (ver MaxOpenSuggestionsPerMachine)
	SelfServiceHelpOpened    = "ajuda-aberta"
	SelfServiceHelpCancelled = "ajuda-encerrada"
)

// HelpCategories: o assunto, na ordem da tela (e a palavra que quem não é da TI usa).
var HelpCategories = []struct{ ID, Label string }{
	{"internet", "Internet ou rede"},
	{"impressora", "Impressora"},
	{"lento", "Computador lento ou travando"},
	{"programa", "Um programa não funciona"},
	{"acesso", "Senha ou acesso"},
	{"suspeito", "Algo suspeito (golpe, vírus, mensagem estranha)"},
	{"equipamento", "Monitor, teclado, mouse ou outro equipamento"},
	{"outro", "Outro assunto"},
}

// HelpCategoryLabel: o assunto como a tela mostra.
func HelpCategoryLabel(id string) string {
	for _, c := range HelpCategories {
		if c.ID == id {
			return c.Label
		}
	}
	return id
}

// Estados do atendimento.
const (
	HelpNew       = "novo"
	HelpAttending = "atendendo"
	HelpDone      = "resolvido"
	HelpCancelled = "cancelado" // quem pediu encerrou
)

// HelpOpen: o atendimento ainda espera a TI.
func HelpOpen(state string) bool { return state == HelpNew || state == HelpAttending }

// SelfServiceHelp é o pedido de ajuda que o agente manda.
type SelfServiceHelp struct {
	SelfServiceUser
	Category string `json:"category"`
	Text     string `json:"text"`
	Contact  string `json:"contact,omitempty"`
}

// Clean arruma os textos.
func (h *SelfServiceHelp) Clean() {
	h.Text, h.Contact = CleanText(h.Text), strings.Join(strings.Fields(h.Contact), " ")
}

// Check confere o usuário, o assunto e os textos (já arrumados por Clean).
func (h SelfServiceHelp) Check() error {
	if err := h.SelfServiceUser.Check(); err != nil {
		return err
	}
	if !slices.ContainsFunc(HelpCategories, func(c struct{ ID, Label string }) bool { return c.ID == h.Category }) {
		return errors.New("escolha o assunto")
	}
	if err := CheckSuggestionText(h.Text, MinHelpText, MaxHelpText, true); err != nil {
		return fmt.Errorf("o que está acontecendo: %w", err)
	}
	if err := CheckSuggestionText(h.Contact, 0, MaxHelpContact, false); err != nil {
		return fmt.Errorf("como falar com você: %w", err)
	}
	return nil
}

// SelfServiceHelpClose: quem pediu encerra ("já resolveu").
type SelfServiceHelpClose struct {
	SelfServiceUser
	ID int64 `json:"id"`
}

// SelfServiceHelpState é o que a Central mostra. Servidor anterior, ou com o parâmetro desligado,
// não manda: a aba não aparece.
type SelfServiceHelpState struct {
	Note    string                `json:"note,omitempty"` // o texto fixo da TI ("urgente? ligue ...")
	Tickets []SelfServiceHelpView `json:"tickets,omitempty"`
}

// SelfServiceHelpView é um atendimento da pessoa.
type SelfServiceHelpView struct {
	ID        int64      `json:"id"`
	Category  string     `json:"category"`
	Text      string     `json:"text"`
	State     string     `json:"state"`
	By        string     `json:"by,omitempty"`    // quem da TI assumiu
	Reply     string     `json:"reply,omitempty"` // a última mensagem da TI
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
	ClosedAt  *time.Time `json:"closed_at,omitempty"`
}
