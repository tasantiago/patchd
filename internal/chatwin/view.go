// Package chatwin é a janela da conversa com a equipe de TI, perto do relógio (docs/conversa.md). Ela é da Central: não há programa novo, nem biblioteca de
// fora. A janela aparece por cima das outras sem tirar o teclado de quem está digitando, e chama a pessoa em todos os monitores, até ela perceber.
//
// O que decide (quando chamar, onde pôr, como desenhar) não depende do Windows e se testa em qualquer sistema; as janelas estão em *_windows.go.
package chatwin

import (
	"errors"
	"strings"
	"time"
	"unicode"
)

// ErrUnsupported: a janela só existe no Windows. Nos outros sistemas, a conversa abre no navegador.
var ErrUnsupported = errors.New("a janela da conversa só existe no Windows")

// From é de quem é a mensagem.
type From int

const (
	IT   From = iota
	Me        // a pessoa
	Note      // o que o servidor escreveu
)

// Line é uma mensagem.
type Line struct {
	ID   int64
	At   time.Time // já na hora do computador
	From From
	Text string
}

// View é o que a janela mostra.
type View struct {
	ID     int64
	By     string // o técnico
	Brand  string // o nome da Central
	Lines  []Line
	Ended  string // por que acabou; vazio: está aberta
	Lost   bool   // sem contato com o servidor
	Ask    Ask    // o pedido que espera um Sim ou Não na pergunta do Windows
	Nudges int    // quantas vezes o técnico chamou a atenção
	Quiet  bool   // há uma apresentação em tela cheia: não toca, nem aparece por cima
	Dark   bool
}

// Ask é um pedido da equipe de TI que o Windows está perguntando agora. Pode haver um sem conversa nenhuma (View.ID zero).
type Ask struct {
	By   string
	What string // "ver a sua tela"
}

// None: não há pedido.
func (a Ask) None() bool { return a.What == "" }

// Host é o que a janela pede à Central. As funções são chamadas fora da linha da janela, e podem demorar.
type Host struct {
	Say  func(text string) (problem string)
	End  func() (problem string)
	Seen func() // a pessoa percebeu
	// Shown: a janela está na tela (true), ou virou a bolinha (false).
	Shown func(bool)
}

// lastIT é a última mensagem que chama a pessoa: da TI, ou um aviso do servidor.
func (v View) lastIT() (id int64, text string) {
	for i := len(v.Lines) - 1; i >= 0; i-- {
		if v.Lines[i].From != Me {
			return v.Lines[i].ID, v.Lines[i].Text
		}
	}
	return 0, ""
}

// answered: a pessoa já escreveu.
func (v View) answered() bool {
	for _, l := range v.Lines {
		if l.From == Me {
			return true
		}
	}
	return false
}

// quick são as respostas prontas, enquanto a pessoa não escreveu.
var quick = []string{"Pode falar", "Só um minuto", "Pode me ligar?"}

// initials: as letras do círculo. "ana.souza" e "Ana Souza" dão AS.
func initials(name string) string {
	if i := strings.LastIndexAny(name, `\/`); i >= 0 {
		name = name[i+1:]
	}
	if i := strings.IndexByte(name, '@'); i > 0 {
		name = name[:i]
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	if len(words) == 0 {
		return "TI"
	}
	first := []rune(words[0])
	out := []rune{first[0]}
	if len(words) > 1 {
		out = append(out, []rune(words[len(words)-1])[0])
	} else if len(first) > 1 {
		out = append(out, first[1])
	}
	return strings.ToUpper(string(out))
}

// oneLine junta o texto numa linha, para o cartão.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// transcript é a conversa em texto, para o leitor de tela.
func (v View) transcript() string {
	var b strings.Builder
	for _, l := range v.Lines[max(0, len(v.Lines)-30):] {
		switch l.From {
		case IT:
			b.WriteString(v.By + ", da TI: ")
		case Me:
			b.WriteString("Você: ")
		}
		b.WriteString(l.Text + "\r\n")
	}
	return b.String()
}

// status é a linha embaixo do nome.
func (v View) status() string {
	switch {
	case v.Ended != "":
		return "Conversa encerrada"
	case v.Lost:
		return "Sem contato com o servidor. Tentando de novo…"
	case v.Brand != "":
		return "Equipe de TI · " + v.Brand
	}
	return "Equipe de TI"
}

// safety é o lembrete fixo; com um pedido para ver a tela, a janela diz onde responder.
func (v View) safety() (text string, warn bool) {
	if !v.Ask.None() {
		return "Pedido para " + v.Ask.What + ": responda Sim ou Não na pergunta do Windows, neste ou em outro monitor.", true
	}
	return "A TI nunca pede a sua senha.", false
}

// Theme são as cores.
type Theme struct {
	Back, Panel, Text, Muted, Border Color
	Head, Head2, HeadText, HeadMuted Color
	Mine, Mine2, MineText            Color
	Theirs, TheirsText               Color
	Safe, SafeText, Warn, WarnText   Color
	Accent, AccentText, Badge, Ring  Color
}

// As cores são as da Central (internal/userapp/style.go).
var light = Theme{
	Back: 0xf4f7fb, Panel: 0xffffff, Text: 0x152947, Muted: 0x506585, Border: 0xdce5f2,
	Head: 0x255fd2, Head2: 0x173f94, HeadText: 0xffffff, HeadMuted: 0xe9f0ff,
	Mine: 0x2b66dc, Mine2: 0x1f52bd, MineText: 0xffffff,
	Theirs: 0xffffff, TheirsText: 0x152947,
	Safe: 0xe7f0ff, SafeText: 0x1b4596, Warn: 0xfff1cf, WarnText: 0x6d4300,
	Accent: 0x2155c4, AccentText: 0xffffff, Badge: 0xd92d3a, Ring: 0x3b82f6,
}

var dark = Theme{
	Back: 0x111927, Panel: 0x1b2638, Text: 0xeaf0fa, Muted: 0xa3b3cc, Border: 0x2e3d55,
	Head: 0x2559c4, Head2: 0x142f6b, HeadText: 0xffffff, HeadMuted: 0xd3e1ff,
	Mine: 0x2f6ae0, Mine2: 0x2454b8, MineText: 0xffffff,
	Theirs: 0x223049, TheirsText: 0xeaf0fa,
	Safe: 0x1a2c4e, SafeText: 0xbcd3ff, Warn: 0x4a3508, WarnText: 0xffe1a1,
	Accent: 0x3069df, AccentText: 0xffffff, Badge: 0xe5484d, Ring: 0x60a5fa,
}
