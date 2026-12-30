package userapp

import (
	"context"
	"reflect"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/chatwin"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A janela da conversa perto do relógio (internal/chatwin): só no Windows. Sem ela, ou se ela não abrir, a conversa é a página do navegador.

// TalkWindow é a janela da conversa. Show devolve false quando não há mais janela.
type TalkWindow interface {
	Show(chatwin.View) bool
	Reveal() bool
}

const (
	talkFeed = 500 * time.Millisecond // de quanto em quanto se confere se há o que levar à janela
	talkIdle = 5 * time.Second        // minimizada, ou com uma apresentação: de quanto em quanto se pergunta ao servidor
	// talkGrace: o agente parou de falar da conversa sem dizer que ela acabou (ele está reiniciando, por exemplo): por este tanto, a janela só avisa.
	talkGrace = 90 * time.Second
)

// TalkHost é o que a janela pede à Central.
func (a *App) TalkHost(ctx context.Context) chatwin.Host {
	do := func(action string) func(string) string {
		return func(text string) string {
			problem := a.doTalk(ctx, action, text)
			a.pushTalk()
			return problem
		}
	}
	end := do(protocol.TalkEnd)
	return chatwin.Host{
		Say: do(protocol.TalkSay),
		End: func() string { return end("") },
		Seen: func() {
			if id := a.talkInWindow(); id != 0 {
				a.askTalk(ctx, id, protocol.TalkSeen, "")
			}
		},
		Shown: func(on bool) {
			a.talk.mu.Lock()
			a.talk.hidden = !on
			a.talk.mu.Unlock()
		},
	}
}

// RevealTalk traz a janela da conversa para a frente, quando a pessoa clica no aviso. false: não há; abre-se a página.
func (a *App) RevealTalk(tab string) bool {
	return tab == tabTalk && a.talkInWindow() != 0 && a.Window.Reveal()
}

// talkInWindow: a conversa que está na janela; 0: nenhuma.
func (a *App) talkInWindow() int64 {
	a.talk.mu.Lock()
	defer a.talk.mu.Unlock()
	return a.talk.window
}

// openTalkWindow põe a conversa id na janela, e a mantém em dia até acabar. false: não há janela.
func (a *App) openTalkWindow(ctx context.Context, id int64, presenting func() bool, fallback func()) bool {
	if a.Window == nil {
		return false
	}
	t := &a.talk
	t.mu.Lock()
	already := t.window == id
	t.window, t.hidden = id, false
	t.mu.Unlock()
	if !a.pushTalk() {
		t.mu.Lock()
		t.window = 0
		t.mu.Unlock()
		return false
	}
	if !already {
		go a.feedTalk(ctx, id, presenting, fallback)
	}
	return true
}

// feedTalk lê a conversa no servidor e leva à janela o que mudou.
func (a *App) feedTalk(ctx context.Context, id int64, presenting func() bool, fallback func()) {
	t := &a.talk
	tick := time.NewTicker(talkFeed)
	defer tick.Stop()
	asked := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		quiet := presenting != nil && presenting()
		t.mu.Lock()
		if t.window != id || t.call == nil || t.call.ID != id { // outra conversa tomou o lugar
			t.mu.Unlock()
			return
		}
		t.quiet = quiet
		over, hidden := t.over, t.hidden
		t.mu.Unlock()
		switch {
		case over:
		case quiet || hidden:
			if time.Since(asked) < talkIdle {
				break
			}
			action := protocol.TalkPeek
			if asked = time.Now(); quiet {
				action = protocol.TalkBusy
			}
			a.askTalk(ctx, id, action, "")
		default:
			a.readTalk(ctx)
		}
		alive := a.pushTalk()
		t.mu.Lock()
		done := t.ending(time.Now()) != ""
		if (done || !alive) && t.window == id {
			t.window = 0
		}
		t.mu.Unlock()
		if !alive && !done && ctx.Err() == nil {
			fallback()
		}
		if done || !alive {
			return
		}
	}
}

// pushTalk leva à janela a conversa e o pedido que está na tela, se algo mudou. false: não há mais janela.
func (a *App) pushTalk() bool {
	if a.Window == nil {
		return false
	}
	t := &a.talk
	t.pushing.Lock()
	defer t.pushing.Unlock()
	v := a.talkWindowView()
	if t.pushed != nil && reflect.DeepEqual(*t.pushed, v) {
		return true
	}
	if !a.Window.Show(v) {
		t.pushed = nil
		return false
	}
	t.pushed = &v
	return true
}

func (a *App) talkWindowView() chatwin.View {
	v := chatwin.View{Brand: Title}
	if c, _ := a.recall(); c.Catalog != nil {
		v.Dark = c.Catalog.Dark
	}
	t := &a.talk
	t.mu.Lock()
	defer t.mu.Unlock()
	v.Quiet = t.quiet
	if t.ask != nil {
		v.Ask = chatwin.Ask{By: clip(oneTalkLine(t.ask.By), 80), What: clip(oneTalkLine(t.ask.What), 80)}
	}
	if t.window == 0 || t.call == nil || t.call.ID != t.window {
		return v
	}
	v.ID, v.By, v.Ended = t.call.ID, clip(oneTalkLine(t.call.By), 80), t.ending(time.Now())
	v.Lost = v.Ended == "" && (t.lost || t.over)
	if t.view == nil {
		return v
	}
	v.Nudges = t.view.Nudges
	for _, l := range t.view.Lines {
		from := chatwin.IT
		switch l.From {
		case protocol.TalkPerson:
			from = chatwin.Me
		case protocol.TalkNote:
			from = chatwin.Note
		}
		v.Lines = append(v.Lines, chatwin.Line{ID: l.ID, At: l.At.In(a.loc()), From: from, Text: l.Text})
	}
	return v
}

func oneTalkLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// ending: por que a conversa acabou; vazio: não se sabe que acabou. Quem chama tem t.mu.
func (t *talkState) ending(now time.Time) string {
	switch {
	case !t.over:
		return ""
	case t.view != nil && t.view.Ended && t.view.EndedBy == protocol.TalkPerson:
		return "Você encerrou a conversa."
	case t.view != nil && t.view.Ended && t.view.EndedBy == "":
		return "A conversa foi encerrada por falta de mensagens."
	case t.view != nil && t.view.Ended, now.Sub(t.overAt) >= talkGrace:
		return "A conversa acabou."
	}
	return ""
}

// setAsk guarda a pergunta que está na tela agora e avisa a janela quando ela muda.
func (a *App) setAsk(q *protocol.TalkAsk, quiet bool) {
	t := &a.talk
	t.mu.Lock()
	changed := (q == nil) != (t.ask == nil) || q != nil && *q != *t.ask
	t.ask, t.quiet = q, quiet
	t.mu.Unlock()
	if changed {
		a.pushTalk()
	}
}

// doTalk faz o que a pessoa pediu (dizer, encerrar), na página ou na janela. problem: por que não foi.
func (a *App) doTalk(ctx context.Context, action, text string) (problem string) {
	t := &a.talk
	t.mu.Lock()
	call, over := t.call, t.over
	t.mu.Unlock()
	if call == nil || over {
		return ""
	}
	text = protocol.CleanText(text)
	if err := protocol.CheckTalkText(text); action == protocol.TalkSay && err != nil {
		problem = err.Error()
	} else if resp := a.askTalk(ctx, call.ID, action, text); !resp.OK && resp.Code != localapi.CodeNoTalk {
		problem = userError(resp)
	}
	if problem == "" {
		return ""
	}
	return "Não foi: " + strings.TrimSuffix(problem, ".") + "."
}
