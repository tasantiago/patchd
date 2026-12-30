package chatwin

import "time"

// Level é o quanto chamar a pessoa agora.
type Level int

const (
	Quiet  Level = iota
	Soft         // ela está na conversa: só o som, e o botão da barra de tarefas pisca
	Strong       // moldura e cartão em todos os monitores, e som
)

const (
	talking = 45 * time.Second // mexeu na conversa há menos que isto: está nela
	away    = time.Minute      // sem teclado nem mouse há mais que isto: não está na mesa
	back    = 5 * time.Second
)

// reminders: quanto esperar, sem a pessoa perceber, para chamar de novo. Depois da última, só os cartões ficam.
var reminders = []time.Duration{25 * time.Second, time.Minute, 2 * time.Minute}

// Attention decide quando chamar a pessoa. Quem percebeu não é mais chamado; quem saiu da mesa é chamado quando volta.
type Attention struct {
	last    int64 // a última mensagem da equipe de TI
	nudges  int   // quantas vezes o técnico apertou "Chamar a atenção"
	waiting bool  // há algo que a pessoa ainda não percebeu
	calling bool  // e ela já foi chamada em todos os monitores: os cartões estão neles
	next    time.Time
	sent    int
	gone    bool // não havia ninguém na mesa quando foi chamada
	touched time.Time
}

// Now é o que se sabe neste instante. Idle: há quanto tempo ninguém mexe no computador.
type Now struct {
	At     time.Time
	Last   int64
	Nudges int
	Idle   time.Duration
}

// Step diz se é hora de chamar.
func (a *Attention) Step(n Now) Level {
	fresh, nudged := n.Last > a.last, n.Nudges > a.nudges
	a.last, a.nudges = max(a.last, n.Last), n.Nudges
	switch {
	case nudged:
		return a.call(n)
	case fresh && !a.touched.IsZero() && n.At.Sub(a.touched) < talking && n.Idle < away:
		a.waiting, a.sent, a.next = true, 0, n.At.Add(reminders[0])
		return Soft
	case fresh:
		return a.call(n)
	case !a.waiting:
		return Quiet
	case a.gone:
		if n.Idle < back {
			return a.call(n)
		}
		return Quiet
	case a.sent < len(reminders) && !n.At.Before(a.next):
		sent := a.sent + 1
		l := a.call(n)
		a.sent = sent
		if sent < len(reminders) {
			a.next = n.At.Add(reminders[sent])
		}
		return l
	}
	return Quiet
}

func (a *Attention) call(n Now) Level {
	a.waiting, a.calling, a.gone = true, true, n.Idle >= away
	a.sent, a.next = 0, n.At.Add(reminders[0])
	return Strong
}

// Touch: a pessoa mexeu na conversa, num cartão ou na bolinha.
func (a *Attention) Touch(now time.Time) {
	a.touched, a.waiting, a.calling, a.gone = now, false, false, false
}

// Cards: os cartões ficam nos outros monitores até a pessoa perceber.
func (a *Attention) Cards() bool { return a.calling }

// Waiting: há algo que ela ainda não percebeu.
func (a *Attention) Waiting() bool { return a.waiting }
