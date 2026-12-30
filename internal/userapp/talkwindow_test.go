package userapp

import (
	"context"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/chatwin"
	"github.com/tasantiago/patchd/internal/protocol"
)

// janelaFalsa guarda o que a Central mandou mostrar.
type janelaFalsa struct {
	mu      sync.Mutex
	vista   []chatwin.View
	fechada bool
	frente  int
}

func (j *janelaFalsa) Show(v chatwin.View) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	if !j.fechada {
		j.vista = append(j.vista, v)
	}
	return !j.fechada
}

func (j *janelaFalsa) Reveal() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.frente++
	return !j.fechada
}

func (j *janelaFalsa) ultima() (v chatwin.View, n int) {
	j.mu.Lock()
	defer j.mu.Unlock()
	if n = len(j.vista); n > 0 {
		v = j.vista[n-1]
	}
	return v, n
}

func centralComJanela(t *testing.T, f *agenteFalso, tela func() bool) (a *App, j *janelaFalsa, h chatwin.Host, abriu chan string, avisos chan Notice) {
	t.Helper()
	a, j = New(f.call), &janelaFalsa{}
	a.Addr, a.Window = "127.0.0.1:5555", j
	abriu, avisos = make(chan string, 9), make(chan Notice, 9)
	ctx, para := context.WithCancel(t.Context())
	acabou := make(chan bool)
	go func() {
		a.WatchTalk(ctx, 5*time.Millisecond, func(u string) { abriu <- u }, tela, avisos)
		close(acabou)
	}()
	t.Cleanup(func() { para(); <-acabou })
	return a, j, a.TalkHost(ctx), abriu, avisos
}

func (j *janelaFalsa) mostra(f func(chatwin.View) bool) func() bool {
	return func() bool { v, n := j.ultima(); return n > 0 && f(v) }
}

func TestConversaNaJanela(t *testing.T) {
	f := &agenteFalso{}
	a, j, h, abriu, avisos := centralComJanela(t, f, nil)
	if a.RevealTalk(tabTalk) {
		t.Error("sem conversa, o clique no aviso abre a página")
	}
	f.faz(func() {
		f.diz(protocol.TalkIT, "tecnico", "Bom dia!")
		f.chamada = &protocol.TalkCall{ID: 7, By: "tecnico"}
	})
	espera(t, j.mostra(func(v chatwin.View) bool {
		return v.ID == 7 && v.By == "tecnico" && v.Brand == Title && len(v.Lines) == 1 && v.Lines[0].From == chatwin.IT && v.Ended == "" && !v.Lost
	}))
	nada(t, abriu, "o navegador abriu junto com a janela")
	nada(t, avisos, "o aviso do ícone junto com a janela")
	if !a.RevealTalk(tabTalk) || j.frente != 1 || a.RevealTalk("") {
		t.Error("o clique no aviso traz a janela; os outros abrem a página")
	}

	// A mensagem nova chega sozinha; a repetida não incomoda a janela.
	f.faz(func() { f.diz(protocol.TalkNote, "", "tecnico pediu para ver a sua tela.") })
	espera(t, j.mostra(func(v chatwin.View) bool { return len(v.Lines) == 2 && v.Lines[1].From == chatwin.Note }))
	_, antes := j.ultima()
	time.Sleep(3 * talkFeed)
	if _, n := j.ultima(); n != antes {
		t.Errorf("%d visões iguais", n-antes)
	}

	if p := h.Say("  Pode sim "); p != "" {
		t.Error(p)
	}
	if v, _ := j.ultima(); len(v.Lines) != 3 || v.Lines[2].From != chatwin.Me || v.Lines[2].Text != "Pode sim" {
		t.Errorf("a resposta aparece na hora: %+v", v)
	}
	if p := h.Say(strings.Repeat("a", protocol.MaxTalkText+1)); !strings.HasPrefix(p, "Não foi: ") {
		t.Errorf("a longa demais: %q", p)
	}
	h.Seen()
	if f.conta(protocol.TalkSeen) != 1 {
		t.Error("o técnico não soube que ela percebeu")
	}

	// Sem o servidor, a janela diz, e volta sozinha.
	f.faz(func() { f.fora = true })
	espera(t, j.mostra(func(v chatwin.View) bool { return v.Lost }))
	if p := h.Say("oi"); !strings.HasPrefix(p, "Não foi: ") {
		t.Errorf("sem o servidor: %q", p)
	}
	f.faz(func() { f.fora = false })
	espera(t, j.mostra(func(v chatwin.View) bool { return !v.Lost }))

	// O agente que reinicia no meio: a janela espera, e não diz que acabou.
	f.faz(func() { f.chamada = nil })
	espera(t, j.mostra(func(v chatwin.View) bool { return v.Lost && v.Ended == "" }))
	f.faz(func() { f.chamada = &protocol.TalkCall{ID: 7, By: "tecnico"} })
	espera(t, j.mostra(func(v chatwin.View) bool { return !v.Lost }))

	// O técnico chama a atenção.
	f.faz(func() { f.chamou = 1 })
	espera(t, j.mostra(func(v chatwin.View) bool { return v.Nudges == 1 }))
	nada(t, abriu, "a página abriu por causa da chamada, com a janela aberta")

	if p := h.End(); p != "" {
		t.Error(p)
	}
	espera(t, j.mostra(func(v chatwin.View) bool { return v.ID == 7 && v.Ended == "Você encerrou a conversa." }))
	espera(t, func() bool { return a.talkInWindow() == 0 })
	if h.Say("tarde") != "" || a.RevealTalk(tabTalk) {
		t.Error("depois do fim")
	}
	// A seguinte.
	f.faz(func() {
		f.acabou, f.fim, f.linhas, f.chamada = false, "", nil, &protocol.TalkCall{ID: 8, By: "outro"}
	})
	espera(t, j.mostra(func(v chatwin.View) bool { return v.ID == 8 && v.By == "outro" }))
}

// Minimizada, a conversa não conta como lida.
func TestConversaMinimizada(t *testing.T) {
	f := &agenteFalso{chamada: &protocol.TalkCall{ID: 7, By: "tecnico"}}
	a, j, h, _, _ := centralComJanela(t, f, nil)
	espera(t, j.mostra(func(v chatwin.View) bool { return v.ID == 7 }))
	h.Shown(false)
	time.Sleep(2 * talkFeed)
	lidas := f.conta(protocol.TalkRead)
	time.Sleep(3 * time.Second)
	if f.conta(protocol.TalkRead) != lidas {
		t.Error("minimizada, contou como lida")
	}
	espera(t, func() bool { return f.conta(protocol.TalkPeek) > 0 })
	h.Shown(true)
	espera(t, func() bool { return f.conta(protocol.TalkRead) > lidas })
	if a.talkInWindow() != 7 {
		t.Error("saiu da janela")
	}
}

// A pergunta do Windows chama a atenção mesmo sem conversa, e a janela sabe quando há uma apresentação.
func TestPedidoNaTelaSemConversa(t *testing.T) {
	var tela atomic.Bool
	f := &agenteFalso{pede: &protocol.TalkAsk{By: "tecnico", What: "ver a sua tela"}}
	_, j, _, abriu, avisos := centralComJanela(t, f, tela.Load)
	espera(t, j.mostra(func(v chatwin.View) bool {
		return v.ID == 0 && v.Ask == chatwin.Ask{By: "tecnico", What: "ver a sua tela"} && !v.Quiet
	}))
	f.faz(func() { f.pede = nil })
	espera(t, j.mostra(func(v chatwin.View) bool { return v.Ask.None() }))
	tela.Store(true)
	f.faz(func() { f.pede = &protocol.TalkAsk{By: "outro", What: "ver a sua tela"} })
	espera(t, j.mostra(func(v chatwin.View) bool { return !v.Ask.None() && v.Quiet }))
	nada(t, abriu, "abriu")
	nada(t, avisos, "avisou")
}

// A janela que não abre, ou que se perde no meio, dá lugar à página.
func TestSemJanelaAbreAPagina(t *testing.T) {
	f := &agenteFalso{}
	a, j, _, abriu, avisos := centralComJanela(t, f, nil)
	j.fechada = true
	f.faz(func() { f.chamada = &protocol.TalkCall{ID: 7, By: "tecnico"} })
	if u := recebe(t, abriu, "a página"); u != a.URL()+"conversa" {
		t.Errorf("abriu %s", u)
	}
	recebe(t, avisos, "o aviso")

	f = &agenteFalso{chamada: &protocol.TalkCall{ID: 8, By: "tecnico"}}
	_, j, _, abriu, _ = centralComJanela(t, f, nil)
	espera(t, j.mostra(func(v chatwin.View) bool { return v.ID == 8 }))
	j.mu.Lock()
	j.fechada = true
	j.mu.Unlock()
	f.faz(func() { f.diz(protocol.TalkIT, "tecnico", "Oi?") })
	recebe(t, abriu, "a página, no lugar da janela que se perdeu")
	nada(t, abriu, "a página de novo")
}

// Sem janela (Mac e Linux), o técnico que chama a atenção reabre a página.
func TestChamarAAtencaoNoNavegador(t *testing.T) {
	f := &agenteFalso{chamada: &protocol.TalkCall{ID: 7, By: "tecnico"}}
	a, abriu, avisos := centralDaConversa(t, f, nil)
	recebe(t, abriu, "a página")
	recebe(t, avisos, "o aviso")
	f.faz(func() { f.chamou = 1 })
	recebe(t, abriu, "a página de novo")
	if n := recebe(t, avisos, "o aviso"); !strings.Contains(n.Talk, "está chamando você") {
		t.Errorf("%q", n.Talk)
	}
	nada(t, abriu, "uma chamada, uma página")
	f.faz(func() { f.chamou = 2 })
	get(a, a.base()+"conversa/mensagens") // com a página aberta também: ela pode estar noutro monitor
	recebe(t, abriu, "a página na segunda chamada")
}

func TestFimDaConversa(t *testing.T) {
	agora := time.Now()
	s := talkState{}
	if s.ending(agora) != "" {
		t.Error("a aberta")
	}
	s.over, s.overAt = true, agora
	if s.ending(agora) != "" || s.ending(agora.Add(talkGrace)) != "A conversa acabou." {
		t.Error("a que o agente parou de contar")
	}
	for fim, quer := range map[string]string{protocol.TalkPerson: "Você encerrou a conversa.", protocol.TalkIT: "A conversa acabou.", "": "A conversa foi encerrada por falta de mensagens."} {
		if s.view = (&protocol.TalkView{Ended: true, EndedBy: fim}); s.ending(agora) != quer {
			t.Errorf("%q: %q", fim, s.ending(agora))
		}
	}
}
