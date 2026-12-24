package solve

import (
	"slices"

	"github.com/tasantiago/patchd/internal/ease"
	"github.com/tasantiago/patchd/internal/screens"
)

// O que um atalho apertado sem querer muda (internal/ease): são as ligações do "mexi em alguma coisa". Cada recurso tem
// quem precise dele, e por isso a pessoa lê o que está ligado e escolhe.

// easeWords: o que está ligado, por que incomoda e o atalho que o desliga.
var easeWords = map[string]struct{ state, title, do, page string }{
	ease.SlowKeys:  {Bad, "As teclas de filtragem estão ligadas", "Por isso o teclado ignora o toque rápido, e parece que parou. Elas se ligam sozinhas quando se segura o Shift da direita por 8 segundos.", ease.PageKeyboard},
	ease.Sticky:    {Warn, "As teclas de aderência estão ligadas", "Por isso o Shift, o Ctrl e o Alt ficam presos depois de soltos, e as letras viram atalhos. Elas se ligam sozinhas com cinco toques no Shift.", ease.PageKeyboard},
	ease.MouseKeys: {Warn, "O teclado numérico está movendo a setinha do mouse", "Por isso os números da direita não saem.", ease.PageKeyboard},
	ease.Swapped:   {Warn, "Os botões do mouse estão trocados", "O da direita faz o que o da esquerda faria. Quem usa a mão esquerda costuma preferir assim.", ease.PageMouse},
	ease.Magnifier: {Bad, "A Lupa está ligada", "Por isso tudo está enorme, e a tela anda com o mouse.", ease.Magnifier},
	ease.Reader:    {Warn, "O leitor de tela está ligado", "É ele que fala em voz alta o que está na tela.", ease.Reader},
	ease.Contrast:  {Warn, "O alto contraste está ligado", "Por isso as cores mudaram, com o fundo preto.", ease.Contrast},
	ease.Gray:      {Bad, "As cores da tela estão desligadas", "Um filtro deixa tudo em preto e branco.", ease.Gray},
	ease.Colors:    {Warn, "Há um filtro de cores ligado", "Por isso as cores estão diferentes.", ease.Colors},
	ease.NoIcons:   {Warn, "Os ícones da área de trabalho estão escondidos", "Nada foi apagado. Clique com o botão direito num espaço vazio da área de trabalho e escolha Exibir › Mostrar ícones da área de trabalho.", ""},
	ease.BarHides:  {Warn, "A barra de tarefas se esconde sozinha", "Leve o mouse até a beirada da tela: ela aparece. Para deixá-la sempre à vista, mude nas configurações.", ease.PageBar},
	ease.BarMoved:  {Warn, "A barra de tarefas não está embaixo", "Ela foi arrastada para outro lado da tela.", ease.PageBar},
}

// easeKeys: o atalho que desliga cada um, por sistema.
var easeKeys = map[string]map[string]string{
	"windows": {ease.Magnifier: "Windows + Esc", ease.Reader: "Windows + Ctrl + Enter", ease.Gray: "Windows + Ctrl + C", ease.Colors: "Windows + Ctrl + C", ease.Contrast: "Alt e Shift da esquerda, com Print Screen",
		ease.MouseKeys: "Alt e Shift da esquerda, com Num Lock"},
	"darwin": {ease.Reader: "⌘ + F5", ease.Magnifier: "⌥ + ⌘ + 8"},
	"linux":  {ease.Reader: "Super + Alt + S", ease.Magnifier: "Super + Alt + 8"},
}

// turnedOn conta o que está ligado, da lista pedida.
func (j *judge) turnedOn(s *ease.State, which ...string) {
	for _, what := range which {
		if !s.Has(what) {
			continue
		}
		w := easeWords[what]
		if keys := easeKeys[j.OS][what]; keys != "" {
			w.do += " Para desligar, aperte " + keys + "."
		}
		c := j.add(w.state, w.title, w.do)
		switch {
		case slices.Contains(s.CanOff, what):
			c.Act = ActOff + ":" + what
		case slices.Contains(s.Pages, w.page):
			c.Act = ActPage + ":" + w.page
		}
	}
}

// keyboard: o teclado (e o mouse) que faz outra coisa, ou nada.
func (j *judge) keyboard() (fine string, try []string) {
	try = []string{
		"Só algumas teclas falham? Desligue o teclado, vire-o e bata de leve: costuma ser sujeira.",
		"É sem fio? Troque a pilha, e tire e ponha de novo o receptor da entrada USB.",
		"É com fio? Ponha em outra entrada, direto no computador.",
		"Reinicie o computador.",
	}
	s := j.Ease
	if s == nil || !s.Read {
		j.add(Unknown, "Não deu para conferir o teclado deste computador", "")
		return "", try
	}
	if s.Remote {
		j.add(Unknown, "Você está usando este computador de longe", "O teclado e o mouse são os do computador que está na sua frente: confira nele.")
		return "", try
	}
	if s.NoKeyboard {
		j.add(Bad, "O computador não vê nenhum teclado", "Confira o cabo. É sem fio? Troque a pilha, e tire e ponha de novo o receptor da entrada USB.")
	}
	j.turnedOn(s, ease.SlowKeys, ease.Sticky, ease.MouseKeys, ease.Swapped)
	if s.Caps {
		j.add(Warn, "O Caps Lock está ligado", "Por isso tudo sai em maiúsculas. Aperte Caps Lock uma vez.")
	}
	j.layout(s)
	if s.NumOff {
		j.add(OK, "O Num Lock está desligado", "Os números da direita não saem? Aperte Num Lock uma vez.")
	}
	if slices.Contains(s.Pages, ease.OnScreen) {
		c := j.add(OK, "Enquanto isso, dá para escrever com o mouse", "O teclado virtual abre em cima das janelas.")
		c.Act, c.Tip = ActPage+":"+ease.OnScreen, true
	}
	return "Nada de diferente nas configurações do teclado: o problema deve ser nele", try
}

// layout: o arranjo das teclas. O Mac vendido aqui costuma vir com o americano: nele, só se conta qual é.
func (j *judge) layout(s *ease.State) {
	if s.Layout == nil {
		return
	}
	other, can := s.Best()
	title := "O teclado está em " + s.Layout.Name
	switch {
	case s.Layout.Ours && can:
		j.add(OK, title, "O seu não tem a tecla Ç? Então troque para "+other.Name+".").Act = ActLayout + ":" + other.ID
	case s.Layout.Ours, j.OS == "darwin":
		j.add(OK, title, "")
	default:
		c := j.add(Warn, title, "Por isso o Ç, os acentos, a barra e o ? saem trocados.")
		switch {
		case can:
			c.Act = ActLayout + ":" + other.ID
		case slices.Contains(s.Pages, ease.PageLanguage):
			where := "em Idioma, abra Português (Brasil) e acrescente o teclado ABNT2"
			if j.OS == "linux" {
				where = "nas configurações do teclado, acrescente Português (Brasil)"
			}
			c.Do += " Falta pôr o do Brasil: " + where + "."
			c.Act = ActPage + ":" + ease.PageLanguage
		}
	}
}

// looks: a tela que virou, mudou de cor ou de tamanho, ou perdeu os ícones.
func (j *judge) looks() (fine string, try []string) {
	zoom, full := "Ctrl + 0 (zero)", "F11"
	if j.OS == "darwin" {
		zoom, full = "⌘ + 0 (zero)", "⌃ + ⌘ + F"
	}
	try = []string{
		"Só o navegador está com as letras grandes ou pequenas? Aperte " + zoom + ".",
		"A janela tomou a tela toda, sem barra nem botões? Aperte " + full + ".",
		"Está escura? Procure a tecla do sol no teclado do notebook, ou os botões do monitor.",
		"Pisca, ou tem riscos e manchas? É a tela ou o cabo: abra um chamado, com uma foto feita pelo celular.",
	}
	e, s := j.Ease, j.Screens
	if (e != nil && e.Remote) || (s != nil && s.Remote) {
		j.add(Unknown, "Você está usando este computador de longe", "A tela é a do computador que está na sua frente: confira nele.")
		return "", try
	}
	if s != nil {
		j.shape(s)
	}
	if e == nil || !e.Read {
		j.add(Unknown, "Não deu para conferir as configurações da tela", "")
		return "", try
	}
	j.turnedOn(e, ease.Magnifier, ease.Gray, ease.Contrast, ease.Colors, ease.Reader, ease.NoIcons, ease.BarHides, ease.BarMoved)
	return "Nada de diferente nas configurações da tela", try
}

// shape: a tela virada, ou menor do que ela é.
func (j *judge) shape(s *screens.State) {
	for _, x := range s.Screens {
		name := ""
		if l := x.Label(); l != "" && s.Active() > 1 {
			name = " (" + l + ")"
		}
		act := ""
		if x.Device != "" {
			act = ActTurn + ":" + x.Device
		}
		switch {
		case x.Turned == 180:
			j.add(Bad, "A tela"+name+" está de cabeça para baixo", "").Act = act
		case x.Turned != 0:
			j.add(Warn, "A tela"+name+" está virada de lado", "O monitor está em pé de propósito? Então deixe assim.").Act = act
		}
		if !x.Active || !x.Small() {
			continue
		}
		c := j.add(Warn, "A tela"+name+" está em "+x.Size.String()+", e o tamanho dela é "+x.Best.String(), "Por isso as letras saem grandes e borradas.")
		switch {
		case s.Mode == screens.Repeat && s.CanSet: // a outra manda no tamanho
			c.Do += " É o tamanho que a outra tela aceita: estendendo, cada uma usa o seu."
			c.Act = ActScreen + ":" + screens.Extend
		case j.Ease != nil && slices.Contains(j.Ease.Pages, ease.PageDisplay):
			c.Do += " Nas configurações, em Resolução da tela, escolha a recomendada."
			c.Act = ActPage + ":" + ease.PageDisplay
		}
	}
}

// typing: o que o teclado faz com uma senha.
func (j *judge) typing() {
	s := j.Ease
	if s == nil || !s.Read || s.Remote {
		return
	}
	if s.Caps {
		j.add(Warn, "O Caps Lock está ligado agora", "A senha sai toda em maiúsculas, e não é aceita. Aperte Caps Lock uma vez e tente de novo.")
	}
	j.turnedOn(s, ease.SlowKeys, ease.Sticky)
	if s.Layout != nil && !s.Layout.Ours && j.OS != "darwin" {
		c := j.add(Warn, "O teclado está em "+s.Layout.Name, "A senha tem ?, /, ;, ç ou outro símbolo? Ele sai trocado.")
		if other, can := s.Best(); can {
			c.Act = ActLayout + ":" + other.ID
		}
	}
}
