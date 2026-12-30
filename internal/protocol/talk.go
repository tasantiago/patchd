package protocol

import (
	"errors"
	"time"
)

// A conversa entre o técnico e quem está no computador, antes do acesso remoto (docs/conversa.md). Quem começa é o técnico; o agente só leva as
// mensagens entre a Central e o servidor: nada disto é um job, e nada roda no computador por causa dela.
const (
	// CapabilityTalk: o agente entende CheckinResponse.Talk e o leva à Central.
	CapabilityTalk = "conversa-v1"
	// TalkPath: o que a pessoa faz na conversa (TalkRequest); a resposta é a conversa (TalkView).
	TalkPath = "/api/v1/agent/conversa"

	MaxTalkText  = 1000
	MaxTalkLines = 300 // de uma conversa, dos dois lados
)

// TalkRequest.Action.
const (
	TalkRead = "ler"        // a página está aberta na tela da pessoa
	TalkBusy = "ocupada"    // há uma apresentação em tela cheia: a página abre depois
	TalkSay  = "dizer"      // Text
	TalkEnd  = "encerrar"   // a pessoa encerrou
	TalkPeek = "acompanhar" // a Central confere sem a página aberta: não conta como lida
	TalkSeen = "viu"        // a pessoa mexeu na janela da conversa: percebeu
)

// TalkLine.From.
const (
	TalkIT     = "ti"
	TalkPerson = "pessoa"
	TalkNote   = "aviso" // o que o servidor escreveu ("pediu para ver a sua tela")
)

// TalkCall diz ao agente que há uma conversa esperando. Vai no check-in enquanto ela está aberta.
type TalkCall struct {
	ID int64  `json:"id"`
	By string `json:"by"`
	// Account: só com esta conta (o técnico escolheu, ou ela já recebeu). Vazio: a primeira com a sessão ativa.
	Account string `json:"account,omitempty"`
}

// TalkAsk é um pedido da equipe de TI que o sistema está perguntando agora na tela (a Tela remota, ou comandos), com conversa ou sem ela. Só vai do agente à
// Central, que chama a atenção para a pergunta; responder, só nela.
type TalkAsk struct {
	By   string `json:"by"`
	What string `json:"what"` // "ver a sua tela"
}

// TalkRequest é o que o agente manda por quem está na Central. Account é a da sessão, que o agente lê do sistema.
type TalkRequest struct {
	ID          int64  `json:"id"`
	Account     string `json:"account"`
	DisplayName string `json:"display_name,omitempty"`
	Action      string `json:"action"`
	Text        string `json:"text,omitempty"`
}

// Check confere o pedido; Text já passou por CleanText.
func (r TalkRequest) Check() error {
	if err := (SelfServiceUser{Account: r.Account}).Check(); err != nil {
		return err
	}
	switch {
	case r.ID <= 0:
		return errors.New("conversa inválida")
	case r.DisplayName != "" && CheckSuggestionText(r.DisplayName, 1, 256, false) != nil:
		return errors.New("nome fora do formato")
	}
	switch r.Action {
	case TalkRead, TalkBusy, TalkPeek, TalkSeen, TalkEnd:
		if r.Text != "" {
			return errors.New("só a mensagem leva texto")
		}
		return nil
	case TalkSay:
		return CheckTalkText(r.Text)
	}
	return errors.New("ação desconhecida")
}

// CheckTalkText confere uma mensagem, já arrumada por CleanText.
func CheckTalkText(s string) error { return CheckSuggestionText(s, 1, MaxTalkText, true) }

// TalkLine é uma mensagem.
type TalkLine struct {
	ID   int64     `json:"id"`
	At   time.Time `json:"at"`
	From string    `json:"from"`
	By   string    `json:"by,omitempty"`
	Text string    `json:"text"`
}

// TalkView é a conversa, como a pessoa a vê.
type TalkView struct {
	ID    int64      `json:"id"`
	By    string     `json:"by"` // o técnico
	At    time.Time  `json:"at"`
	Lines []TalkLine `json:"lines"`
	// Ended: acabou. EndedBy vazio: por falta de mensagens.
	Ended   bool   `json:"ended,omitempty"`
	EndedBy string `json:"ended_by,omitempty"` // TalkIT ou TalkPerson
	// Nudges: quantas vezes o técnico chamou a atenção. Quando aumenta, a Central chama a pessoa de novo.
	Nudges int `json:"nudges,omitempty"`
}
