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
	SelfServiceHelpReplyPath = "/api/v1/agent/selfservice/help/reply"
	SelfServiceHelpFixPath   = "/api/v1/agent/selfservice/help/fix" // "tente resolver agora"
	SelfServiceHelpPhotoPath = "/api/v1/agent/selfservice/help/photo"
	MinHelpText              = 5
	MaxHelpText              = 1000 // o que está acontecendo
	MaxHelpContact           = 60   // ramal ou outro jeito de falar com a pessoa
	MaxHelpNote              = 1000 // o que a TI escreve
	MaxHelpShown             = 10
	MaxOpenHelp              = 3 // abertos por pessoa
	MaxOpenHelpPerMachine    = 6 // e por máquina (ver MaxOpenSuggestionsPerMachine)
	MinHelpAnswer            = 2
	MaxHelpAnswers           = 30 // mensagens de quem pediu, por pedido
	MaxHelpTalk              = 8  // as últimas mensagens que a Central mostra
	HelpReopenDays           = 7  // quanto tempo depois de encerrado a pessoa ainda diz "não resolveu"
	SelfServiceHelpOpened    = "ajuda-aberta"
	SelfServiceHelpCancelled = "ajuda-encerrada"
	SelfServiceHelpAnswered  = "ajuda-respondida"
	SelfServiceHelpRated     = "ajuda-avaliada"
	MaxHelpPhoto             = 400 << 10 // a foto da tela, já reduzida
	MaxHelpPhotos            = 3         // por pedido
	SelfServiceHelpPhotoSent = "ajuda-foto"
	SelfServiceFixAsked      = "correcao-pedida" // JobID: o job, para acompanhar
)

// Como está a correção que a pessoa pediu.
const (
	SelfFixRunning = "andamento"
	SelfFixDone    = "feito"
	SelfFixFailed  = "falhou"
)

// SelfServiceHelpFix: quem usa o computador pede uma das correções que a TI liberou.
type SelfServiceHelpFix struct {
	SelfServiceUser
	Fix string `json:"fix"`
}

// Check confere o usuário e o nome (se ele está na lista, quem sabe é o servidor).
func (h SelfServiceHelpFix) Check() error {
	if err := h.SelfServiceUser.Check(); err != nil {
		return err
	}
	if h.Fix == "" || len(h.Fix) > 40 || strings.Trim(h.Fix, "abcdefghijklmnopqrstuvwxyz0123456789-") != "" {
		return errors.New("escolha o que não está funcionando")
	}
	return nil
}

// SelfServiceFixOption é uma correção oferecida na Central.
type SelfServiceFixOption struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Hint  string `json:"hint"`
}

// SelfServiceFixing é a última correção que a pessoa pediu nesta máquina, na última hora.
type SelfServiceFixing struct {
	JobID int64     `json:"job_id"`
	Label string    `json:"label"`
	State string    `json:"state"`
	Text  string    `json:"text,omitempty"` // o que fazer agora
	At    time.Time `json:"at"`
}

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

// O que a pessoa achou do atendimento.
const (
	HelpGood = "bom"
	HelpBad  = "ruim"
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
	// Rating e Text: num pedido já resolvido, o que a pessoa achou (HelpGood ou HelpBad). Só vão quando o
	// servidor diz que aceita (SelfServiceHelpView.CanRate).
	Rating string `json:"rating,omitempty"`
	Text   string `json:"text,omitempty"`
}

// SelfServiceHelpReply: quem pediu responde à TI, ou diz que não resolveu (o pedido encerrado
// há até HelpReopenDays volta para a fila).
type SelfServiceHelpReply struct {
	SelfServiceUser
	ID   int64  `json:"id"`
	Text string `json:"text"`
}

// SelfServiceHelpPhoto: a foto da tela que quem pediu escolheu mandar, num pedido aberto.
type SelfServiceHelpPhoto struct {
	SelfServiceUser
	ID   int64  `json:"id"`
	JPEG []byte `json:"jpeg"`
}

// Check confere o usuário, o pedido e o tamanho (a imagem, quem abre é o servidor).
func (h SelfServiceHelpPhoto) Check() error {
	if err := h.SelfServiceUser.Check(); err != nil {
		return err
	}
	switch {
	case h.ID <= 0:
		return errors.New("pedido inválido")
	case len(h.JPEG) == 0:
		return errors.New("a foto veio vazia")
	case len(h.JPEG) > MaxHelpPhoto:
		return errors.New("a imagem é grande demais")
	}
	return nil
}

// Clean arruma o texto.
func (h *SelfServiceHelpReply) Clean() { h.Text = CleanText(h.Text) }

// Check confere o usuário, o pedido e o texto (já arrumado por Clean).
func (h SelfServiceHelpReply) Check() error {
	if err := h.SelfServiceUser.Check(); err != nil {
		return err
	}
	if h.ID <= 0 {
		return errors.New("pedido inválido")
	}
	if err := CheckSuggestionText(h.Text, MinHelpAnswer, MaxHelpText, true); err != nil {
		return fmt.Errorf("a resposta: %w", err)
	}
	return nil
}

// SelfServiceHelpState é o que a Central mostra. Servidor anterior, ou com o parâmetro desligado,
// não manda: a aba não aparece.
type SelfServiceHelpState struct {
	Note    string                `json:"note,omitempty"` // o texto fixo da TI ("urgente? ligue ...")
	Tickets []SelfServiceHelpView `json:"tickets,omitempty"`
	// Fixes: o que a pessoa pode tentar antes de pedir (vazio: a TI não liberou, ou o agente é
	// anterior às correções rápidas). Fixing: a última que ela pediu.
	Fixes  []SelfServiceFixOption `json:"fixes,omitempty"`
	Fixing *SelfServiceFixing     `json:"fixing,omitempty"`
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
	// Talk: as últimas mensagens dos dois lados, em ordem, dos pedidos que ainda aceitam resposta.
	// CanReply: a pessoa pode responder (servidor anterior não manda, e a Central não oferece).
	Talk     []SelfServiceHelpLine `json:"talk,omitempty"`
	CanReply bool                  `json:"can_reply,omitempty"`
	// CanPhoto: a pessoa pode mandar uma foto da tela (servidor anterior, ou com a opção desligada,
	// não manda).
	CanPhoto bool `json:"can_photo,omitempty"`
	// CanRate: dá para dizer o que achou do atendimento (servidor anterior não manda).
	CanRate bool `json:"can_rate,omitempty"`
}

// SelfServiceHelpLine é uma mensagem. By vazio: a própria pessoa.
type SelfServiceHelpLine struct {
	At   time.Time `json:"at"`
	By   string    `json:"by,omitempty"`
	Text string    `json:"text"`
}
