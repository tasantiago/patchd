package userapp

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// agenteFalso: o canal local com uma conversa, como o agente a daria.
type agenteFalso struct {
	mu      sync.Mutex
	chamada *protocol.TalkCall
	linhas  []protocol.TalkLine
	fim     string
	acabou  bool
	outra   bool // a conversa é de outra conta
	fora    bool // o servidor não responde
	chamou  int  // quantas vezes o técnico chamou a atenção
	pede    *protocol.TalkAsk
	acoes   []string
}

func (f *agenteFalso) call(_ context.Context, r localapi.Request) (localapi.Response, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch r.Op {
	case localapi.OpTalkCall:
		return localapi.Response{OK: true, TalkCall: f.chamada, TalkAsk: f.pede}, nil
	case localapi.OpTalk:
	default:
		return localapi.Response{}, errors.New("a conversa não depende da loja")
	}
	f.acoes = append(f.acoes, r.Action)
	switch {
	case f.fora:
		return localapi.Response{Code: localapi.CodeUnavailable, Error: "o servidor não respondeu"}, nil
	case f.outra || f.chamada == nil || f.chamada.ID != r.ID:
		return localapi.Response{Code: localapi.CodeNoTalk, Error: "A conversa já acabou."}, nil
	}
	switch r.Action {
	case protocol.TalkSay:
		f.diz(protocol.TalkPerson, `EXEMPLO\ana.souza`, r.Detail)
	case protocol.TalkEnd:
		f.acabou, f.fim = true, protocol.TalkPerson
	}
	return localapi.Response{OK: true, Talk: &protocol.TalkView{ID: r.ID, By: f.chamada.By, Lines: append([]protocol.TalkLine{}, f.linhas...), Ended: f.acabou, EndedBy: f.fim, Nudges: f.chamou}}, nil
}

func (f *agenteFalso) diz(de, por, texto string) {
	f.linhas = append(f.linhas, protocol.TalkLine{ID: int64(len(f.linhas) + 1), At: time.Now(), From: de, By: por, Text: texto})
}

func (f *agenteFalso) faz(g func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	g()
}

func (f *agenteFalso) conta(acao string) (n int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, a := range f.acoes {
		if a == acao {
			n++
		}
	}
	return n
}

func centralDaConversa(t *testing.T, f *agenteFalso, tela func() bool) (a *App, abriu chan string, avisos chan Notice) {
	t.Helper()
	a = New(f.call)
	a.Addr = "127.0.0.1:5555"
	abriu, avisos = make(chan string, 9), make(chan Notice, 9)
	ctx, para := context.WithCancel(t.Context())
	acabou := make(chan bool)
	go func() {
		a.WatchTalk(ctx, 5*time.Millisecond, func(u string) { abriu <- u }, tela, avisos)
		close(acabou)
	}()
	t.Cleanup(func() { para(); <-acabou })
	return a, abriu, avisos
}

func recebe[T any](t *testing.T, c <-chan T, oque string) (v T) {
	t.Helper()
	select {
	case v = <-c:
	case <-time.After(5 * time.Second):
		t.Fatal("não veio: " + oque)
	}
	return v
}

func nada[T any](t *testing.T, c <-chan T, oque string) {
	t.Helper()
	select {
	case v := <-c:
		t.Errorf("%s: %+v", oque, v)
	case <-time.After(60 * time.Millisecond):
	}
}

func TestConversaAbreNaTela(t *testing.T) {
	f := &agenteFalso{}
	a, abriu, avisos := centralDaConversa(t, f, func() bool { return false })
	nada(t, abriu, "sem conversa, nada abre")
	if b := get(a, a.base()+"conversa/mensagens").Body.String(); !strings.Contains(b, "Não há conversa") || strings.Contains(b, "refresh") {
		t.Error("sem conversa")
	}
	f.faz(func() {
		f.diz(protocol.TalkIT, "tecnico", "Bom dia! <b>Sou da TI</b>")
		f.chamada = &protocol.TalkCall{ID: 7, By: "tecnico"}
	})
	if u := recebe(t, abriu, "a página"); u != a.URL()+"conversa" {
		t.Errorf("abriu %s", u)
	}
	n := recebe(t, avisos, "o aviso")
	if titulo, texto := noticeText(n); titulo != "Mensagem da equipe de TI" || !strings.Contains(texto, "tecnico") || a.TabURL(n.Tab()) != a.URL()+"conversa" {
		t.Errorf("%q %q %s", titulo, texto, n.Tab())
	}

	// Sem a página, a mensagem nova do técnico vira aviso, uma vez; a da própria pessoa, não.
	f.faz(func() { f.diz(protocol.TalkIT, "tecnico", "Está\naí?") })
	if n := recebe(t, avisos, "o aviso da segunda"); n.Talk != "tecnico: Está aí?" {
		t.Errorf("%q", n.Talk)
	}
	nada(t, avisos, "aviso repetido")

	r := get(a, a.base()+"conversa")
	if b := r.Body.String(); !strings.Contains(b, "A TI nunca pede a sua senha") || !strings.Contains(b, "tecnico, da equipe de TI") || !strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-src 'self'") {
		t.Errorf("a página: %s", b)
	}
	r = get(a, a.base()+"conversa/mensagens")
	if b := r.Body.String(); !strings.Contains(b, "&lt;b&gt;Sou da TI") || !strings.Contains(b, `http-equiv="refresh"`) || r.Header().Get("X-Frame-Options") != "SAMEORIGIN" ||
		!strings.Contains(r.Header().Get("Content-Security-Policy"), "frame-ancestors 'self'") {
		t.Errorf("as mensagens: %s %v", b, r.Header())
	}

	// Com a página aberta, a mensagem aparece nela, e não num aviso.
	f.faz(func() { f.diz(protocol.TalkIT, "tecnico", "terceira") })
	nada(t, avisos, "aviso com a página aberta")

	diz := func(texto, origem string) int {
		return post(a, a.base()+"conversa/dizer", url.Values{"mensagem": {texto}}, origem).Code
	}
	if c := diz("de fora", "https://exemplo.local"); c != 403 {
		t.Errorf("de outra origem: %d", c)
	}
	casa := "http://" + a.Addr
	if c := diz("  Pode sim  ", casa); c != 303 {
		t.Errorf("dizer: %d", c)
	}
	if b := get(a, a.base()+"conversa/mensagens").Body.String(); !strings.Contains(b, `<li class="eu">Pode sim<small>Você`) || !strings.Contains(b, "terceira") {
		t.Errorf("%s", b)
	}
	// A que não foi volta para o campo.
	f.faz(func() { f.fora = true })
	diz("não perca isto", casa)
	if b := get(a, a.base()+"conversa").Body.String(); !strings.Contains(b, `value="não perca isto"`) || !strings.Contains(b, "Não foi:") {
		t.Errorf("a mensagem se perdeu: %s", b)
	}
	f.faz(func() { f.fora = false })
	diz("", casa)
	if b := get(a, a.base()+"conversa").Body.String(); !strings.Contains(b, "Não foi:") {
		t.Error("a vazia")
	}
	post(a, a.base()+"conversa/encerrar", nil, casa)
	if b := get(a, a.base()+"conversa/mensagens").Body.String(); !strings.Contains(b, "Você encerrou a conversa") || strings.Contains(b, "refresh") {
		t.Errorf("no fim: %s", b)
	}
	if b := get(a, a.base()+"conversa").Body.String(); strings.Contains(b, "conversa/dizer") {
		t.Error("a encerrada ainda deixa escrever")
	}
	nada(t, abriu, "a encerrada abriu de novo")
}

// Numa apresentação, só o aviso; a página abre quando ela termina.
func TestConversaEsperaAApresentacao(t *testing.T) {
	var tela atomic.Bool
	tela.Store(true)
	f := &agenteFalso{chamada: &protocol.TalkCall{ID: 3, By: "tecnico"}}
	_, abriu, avisos := centralDaConversa(t, f, tela.Load)
	if n := recebe(t, avisos, "o aviso"); !strings.Contains(n.Talk, "quando a apresentação terminar") {
		t.Errorf("%q", n.Talk)
	}
	nada(t, abriu, "abriu por cima da apresentação")
	nada(t, avisos, "avisou de novo")
	if f.conta(protocol.TalkBusy) != 1 || f.conta(protocol.TalkRead) != 0 {
		t.Errorf("ações: %v", f.acoes)
	}
	tela.Store(false)
	recebe(t, abriu, "a página, no fim da apresentação")
}

// A de outra conta não abre, nem é perguntada de novo; o agente que reinicia no meio não derruba a conversa.
func TestConversaDeOutraContaEAgenteQueReinicia(t *testing.T) {
	f := &agenteFalso{chamada: &protocol.TalkCall{ID: 3, By: "tecnico"}, outra: true}
	a, abriu, avisos := centralDaConversa(t, f, nil)
	nada(t, abriu, "a conversa de outra conta abriu")
	if len(avisos) != 0 || f.conta(protocol.TalkRead) != 1 || f.conta(protocol.TalkPeek) != 0 {
		t.Errorf("%v", f.acoes)
	}
	f.faz(func() { f.outra, f.chamada = false, &protocol.TalkCall{ID: 4, By: "tecnico"} })
	recebe(t, abriu, "a seguinte")
	recebe(t, avisos, "o aviso")
	f.faz(func() { f.chamada = nil })
	espera(t, func() bool { return a.talk.with() == "" })
	f.faz(func() { f.chamada = &protocol.TalkCall{ID: 4, By: "tecnico"} })
	espera(t, func() bool { return a.talk.with() == "tecnico" })
	nada(t, abriu, "abriu outra vez a mesma")
}

func espera(t *testing.T, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("não aconteceu")
}
