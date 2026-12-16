//go:build linux || darwin

package userapp

import (
	"context"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// O pedido de abrir da segunda execução chega à primeira pelo socket local.
func TestPedidoDeAbrirNoUnix(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", dir) // Linux
	t.Setenv("HOME", dir)            // Mac (Library/Application Support)
	if RequestOpen(300 * time.Millisecond) {
		t.Fatal("sem Central aberta, o pedido não tem quem atenda")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ch, err := OpenRequests(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !RequestOpen(2 * time.Second) {
		t.Fatal("o pedido não foi atendido")
	}
	select {
	case <-ch:
	case <-time.After(2 * time.Second):
		t.Fatal("o pedido não chegou")
	}
	cancel()
	select {
	case _, ok := <-ch:
		if ok {
			t.Fatal("pedido a mais")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("o canal não fechou com o fim")
	}
}

// Sem ícone, os avisos vão para as notificações do sistema; o navegador abre pelo comando do
// sistema.
func TestCentralSemIconeNoUnix(t *testing.T) {
	var mu sync.Mutex
	var rodou [][]string
	oldRun, oldNotify := runDetached, notifyCommand
	t.Cleanup(func() { runDetached, notifyCommand = oldRun, oldNotify })
	runDetached = func(_ context.Context, argv []string) error {
		mu.Lock()
		defer mu.Unlock()
		rodou = append(rodou, argv)
		return nil
	}
	notifyCommand = func(title, text string) []string { return []string{"/notificar", title, text} }
	ctx, cancel := context.WithCancel(context.Background())
	notices := make(chan Notice, 2)
	notices <- Notice{Updates: []string{"Firefox"}}
	notices <- Notice{Tip: "Proteção: 80%"} // só o texto do ícone: sem notificação
	done := make(chan error, 1)
	go func() { done <- RunTray(ctx, TrayOptions{Notices: notices}) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		mu.Lock()
		n := len(rodou)
		mu.Unlock()
		if n >= 1 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(100 * time.Millisecond)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(rodou) != 1 || rodou[0][0] != "/notificar" || !strings.Contains(rodou[0][2], "Firefox") {
		t.Fatalf("notificações: %q", rodou)
	}

	// Os comandos de verdade de cada sistema.
	if runtime.GOOS == "darwin" {
		if got := defaultOpenCommand("http://127.0.0.1:1/"); !slices.Equal(got, []string{"/usr/bin/open", "http://127.0.0.1:1/"}) {
			t.Errorf("abrir: %q", got)
		}
	}
	mac := []string{"/usr/bin/osascript", "-e", "display notification " + appleText(`a "b" \ c`) + " with title " + appleText("t")}
	if appleText(`a "b" \ c`) != `"a \"b\" \\ c"` || len(mac) != 3 {
		t.Errorf("texto do AppleScript: %s", appleText(`a "b" \ c`))
	}
}
