package userapp

import (
	"context"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/tasantiago/patchd/internal/chatwin"
	"github.com/tasantiago/patchd/internal/protocol"
)

// A Central com a janela de verdade: o que chega do agente aparece nela, e o clique da pessoa chega ao agente.
func TestCentralComAJanelaDeVerdade(t *testing.T) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	acha := func(pai uintptr, classe, titulo string) uintptr {
		c, _ := windows.UTF16PtrFromString(classe)
		var n *uint16
		if titulo != "" {
			n, _ = windows.UTF16PtrFromString(titulo)
		}
		h, _, _ := user32.NewProc("FindWindowExW").Call(pai, 0, uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(n)))
		return h
	}
	visivel := func(h uintptr) bool { r, _, _ := user32.NewProc("IsWindowVisible").Call(h); return h != 0 && r != 0 }
	clica := func(h uintptr) { _, _, _ = user32.NewProc("PostMessageW").Call(h, 0x00F5, 0, 0) } // BM_CLICK

	f := &agenteFalso{}
	a := New(f.call)
	a.Addr = "127.0.0.1:5555"
	ctx, para := context.WithCancel(t.Context())
	w, err := chatwin.Start(ctx, a.TalkHost(ctx))
	if err != nil {
		para()
		t.Skip("sem área de trabalho aqui: ", err)
	}
	a.Window = w
	abriu, acabou := make(chan string, 9), make(chan bool)
	go func() {
		a.WatchTalk(ctx, 50*time.Millisecond, func(u string) { abriu <- u }, nil, make(chan Notice, 9))
		close(acabou)
	}()
	t.Cleanup(func() { para(); <-acabou; <-w.Done() })

	janela := acha(0, "patchdConversa", "")
	if janela == 0 || visivel(janela) {
		t.Fatal("a janela existe, e espera escondida: ", janela)
	}
	f.faz(func() {
		f.diz(protocol.TalkIT, "tecnico", "Bom dia! Posso ajudar com a impressora?")
		f.chamada = &protocol.TalkCall{ID: 7, By: "tecnico"}
	})
	espera(t, func() bool { return visivel(janela) })
	espera(t, func() bool { return visivel(acha(janela, "BUTTON", "Pode falar")) })
	clica(acha(janela, "BUTTON", "Pode falar"))
	espera(t, func() bool { return f.conta(protocol.TalkSay) == 1 && f.conta(protocol.TalkSeen) > 0 })
	f.faz(func() {
		if u := f.linhas[len(f.linhas)-1]; u.From != protocol.TalkPerson || u.Text != "Pode falar" {
			t.Errorf("chegou ao agente: %+v", u)
		}
	})
	espera(t, func() bool { return !visivel(acha(janela, "BUTTON", "Pode falar")) })

	// Minimizada; o técnico chama a atenção, e ela volta.
	clica(acha(janela, "BUTTON", "Minimizar a conversa"))
	espera(t, func() bool { return !visivel(janela) })
	f.faz(func() { f.chamou = 1 })
	for range 900 { // minimizada, a Central pergunta a cada talkIdle
		if visivel(janela) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !visivel(janela) {
		t.Fatal("o técnico chamou, e a janela não voltou")
	}

	f.faz(func() { f.acabou, f.fim = true, protocol.TalkIT })
	espera(t, func() bool { return a.talkInWindow() == 0 })
	clica(acha(janela, "BUTTON", "Minimizar a conversa"))
	espera(t, func() bool { return !visivel(janela) })
	if len(abriu) != 0 {
		t.Error("o navegador abriu junto com a janela")
	}
}
