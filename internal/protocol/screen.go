package protocol

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A Tela remota do patchd (docs/tela-remota.md): o agente manda os quadros da tela e recebe
// os cliques e as teclas por HTTPS, na mesma porta do check-in.

// CapabilityScreen: o agente executa o job tela (o do Windows e o do Linux).
const CapabilityScreen = "tela-v1"

// CapabilityScreenNoAsk: o agente sabe abrir sem perguntar, quando a conta na tela é a que um administrador autorizou.
const CapabilityScreenNoAsk = "tela-sem-pergunta-v1"

// ScreenPath: POST ScreenPath+{sessão}. O corpo é o quadro (image/jpeg) ou vazio (sem quadro
// novo); os cabeçalhos abaixo dizem o estado. A resposta é um ScreenReply (JSON).
const ScreenPath = "/api/v1/agent/tela/"

// Os cabeçalhos do envio do agente.
const (
	ScreenHeaderState  = "X-Patchd-Tela-Estado"  // um dos ScreenState*
	ScreenHeaderSize   = "X-Patchd-Tela-Tamanho" // a tela de verdade, "LARGURAxALTURA"
	ScreenHeaderFrame  = "X-Patchd-Tela-Quadro"  // o quadro enviado, "LARGURAxALTURA"
	ScreenHeaderDetail = "X-Patchd-Tela-Detalhe" // o motivo de recusa, erro ou fim (texto curto)
)

// ScreenUnasked: o detalhe do primeiro envio de uma sessão que abriu sem a pergunta; a conta vem depois.
const ScreenUnasked = "sem pergunta: "

// Os estados que o agente informa.
const (
	ScreenStateActive  = "ativa"     // aceita: quadros e entradas
	ScreenStateRefused = "recusada"  // quem está na máquina disse não (ou não respondeu)
	ScreenStateEnded   = "encerrada" // quem está na máquina encerrou
	ScreenStateError   = "erro"      // o agente não conseguiu (sem ninguém logado, falha na captura)
)

// MaxScreenFrame: o maior quadro aceito (bytes).
const MaxScreenFrame = 2 << 20

// MaxScreenPixels: o maior quadro aceito (largura × altura). O agente manda até 1920 de largura; o
// tamanho em bytes não basta, porque um JPEG de uma cor só tem 16.384 × 16.384 em 1 MB e, aberto,
// ocupa mais de 1 GB de memória do servidor.
const MaxScreenPixels = 16 << 20

// MaxScreenText: o maior texto de uma vez (caracteres).
const MaxScreenText = 500

// Os tipos de entrada.
const (
	ScreenClick  = "clique"
	ScreenKey    = "tecla"
	ScreenText   = "texto"
	ScreenScroll = "rolar"
)

// Os botões do clique.
const (
	ScreenLeft   = "esquerdo"
	ScreenRight  = "direito"
	ScreenDouble = "duplo"
)

// ScreenKeys: as teclas e combinações que o painel oferece (a lista é fechada).
var ScreenKeys = []string{"enter", "tab", "esc", "backspace", "delete", "up", "down", "left", "right", "home", "end",
	"pageup", "pagedown", "win", "f5", "ctrl+a", "ctrl+c", "ctrl+v", "ctrl+x", "ctrl+z", "alt+tab", "alt+f4", "win+d", "win+r", "win+e", "ctrl+shift+esc",
	"alt+f2", "ctrl+alt+t"} // o painel só oferece as duas últimas no Linux

// ScreenInput: um clique, uma tecla, um texto ou uma rolagem, em coordenadas da tela de verdade.
type ScreenInput struct {
	Kind   string `json:"k"`
	X      int    `json:"x,omitempty"`
	Y      int    `json:"y,omitempty"`
	Button string `json:"b,omitempty"`
	Key    string `json:"t,omitempty"`
	Text   string `json:"s,omitempty"`
	// Delta: a rolagem, em "dentes" da roda (positivo: para cima).
	Delta int `json:"d,omitempty"`
}

// Check confere a entrada (o agente confere de novo antes de injetar).
func (in ScreenInput) Check() error {
	switch in.Kind {
	case ScreenClick:
		if in.X < 0 || in.Y < 0 || in.X > 32767 || in.Y > 32767 {
			return errors.New("clique fora da tela")
		}
		if in.Button != ScreenLeft && in.Button != ScreenRight && in.Button != ScreenDouble {
			return fmt.Errorf("botão %q desconhecido", in.Button)
		}
	case ScreenKey:
		if !slices.Contains(ScreenKeys, in.Key) {
			return fmt.Errorf("tecla %q desconhecida", in.Key)
		}
	case ScreenText:
		n := utf8.RuneCountInString(in.Text)
		if n == 0 || n > MaxScreenText || !utf8.ValidString(in.Text) || strings.ContainsFunc(in.Text, unicode.IsControl) {
			return fmt.Errorf("texto de 1 a %d caracteres, sem controle", MaxScreenText)
		}
	case ScreenScroll:
		if in.Delta == 0 || in.Delta < -10 || in.Delta > 10 {
			return errors.New("rolagem de -10 a 10")
		}
	default:
		return fmt.Errorf("entrada %q desconhecida", in.Kind)
	}
	return nil
}

// ScreenReply: a resposta ao agente.
type ScreenReply struct {
	// End: a sessão acabou (o admin encerrou, o prazo passou): o agente fecha tudo.
	End    bool          `json:"fim,omitempty"`
	Reason string        `json:"motivo,omitempty"`
	Inputs []ScreenInput `json:"entradas,omitempty"`
}

// ParseScreenSize lê "LARGURAxALTURA" (de 16 a 16384 em cada lado).
func ParseScreenSize(s string) (w, h int, ok bool) {
	a, b, found := strings.Cut(s, "x")
	if !found {
		return 0, 0, false
	}
	w, e1 := strconv.Atoi(a)
	h, e2 := strconv.Atoi(b)
	if e1 != nil || e2 != nil || w < 16 || h < 16 || w > 16384 || h > 16384 {
		return 0, 0, false
	}
	return w, h, true
}

// ScreenSize escreve "LARGURAxALTURA".
func ScreenSize(w, h int) string { return strconv.Itoa(w) + "x" + strconv.Itoa(h) }
