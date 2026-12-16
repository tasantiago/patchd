//go:build !windows

package userapp

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func shHelper(t *testing.T, script string) []string {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("sem /bin/sh")
	}
	return []string{"/bin/sh", "-c", script}
}

// O ícone por auxiliar: "pronto" liga; o texto do Shield vai para ele; "abrir" abre a página;
// "sair" fecha; o aviso vai para as notificações do sistema.
func TestIconePorAuxiliar(t *testing.T) {
	log := filepath.Join(t.TempDir(), "recebido")
	argv := shHelper(t, `echo pronto; read a; echo "$a" >> '`+log+`'; echo abrir; read b; echo "$b" >> '`+log+`'; echo sair; read c`)
	var mu sync.Mutex
	var abertas, avisos []string
	oldRun, oldNotify := runDetached, notifyCommand
	t.Cleanup(func() { runDetached, notifyCommand = oldRun, oldNotify })
	notifyCommand = func(title, text string) []string { return []string{"/notificar", text} }
	runDetached = func(_ context.Context, a []string) error {
		mu.Lock()
		defer mu.Unlock()
		avisos = append(avisos, a[1])
		return nil
	}
	notices := make(chan Notice, 2)
	notices <- Notice{Tip: "Minha Proteção: 80%"}
	done := make(chan error, 1)
	go func() {
		done <- runHelperTray(context.Background(), TrayOptions{Notices: notices, Open: func(tab string) {
			mu.Lock()
			defer mu.Unlock()
			abertas = append(abertas, tab)
		}}, argv)
	}()
	esperarAuxiliar(t, "abrir", func() bool { mu.Lock(); defer mu.Unlock(); return len(abertas) == 1 })
	notices <- Notice{Updates: []string{"Firefox"}, Tip: "Minha Proteção: 90%"}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("o ícone não fechou com o sair")
	}
	b, _ := os.ReadFile(log)
	if got := strings.Split(strings.TrimSpace(string(b)), "\n"); len(got) != 2 || got[0] != `{"tip":"Minha Proteção: 80%"}` || got[1] != `{"tip":"Minha Proteção: 90%"}` {
		t.Fatalf("o auxiliar recebeu: %q", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(avisos) != 1 || !strings.Contains(avisos[0], "Firefox") {
		t.Fatalf("avisos: %q", avisos)
	}
}

// Sem "pronto" (o auxiliar caiu, ou demorou demais): ErrNoTray, e a Central segue sem ícone.
// O fim da Central fecha a entrada do auxiliar, e ele sai.
func TestIconePorAuxiliarSemPronto(t *testing.T) {
	if err := runHelperTray(context.Background(), TrayOptions{}, shHelper(t, `echo falhou >&2; exit 1`)); !errors.Is(err, ErrNoTray) {
		t.Fatalf("auxiliar que caiu: %v", err)
	}
	old := helperReady
	t.Cleanup(func() { helperReady = old })
	helperReady = 300 * time.Millisecond
	inicio := time.Now()
	if err := runHelperTray(context.Background(), TrayOptions{}, shHelper(t, `read x`)); !errors.Is(err, ErrNoTray) || time.Since(inicio) > 5*time.Second {
		t.Fatalf("auxiliar mudo: %v %s", err, time.Since(inicio))
	}
	helperReady = old
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- runHelperTray(ctx, TrayOptions{}, shHelper(t, `echo pronto; read x`)) }()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("o auxiliar não saiu com o fim da Central")
	}
}

// O script do Mac: JavaScript válido (conferido pelo node, sem rodar), com o título como
// literal (aspas, quebra de linha e U+2028 não escapam do texto), e os seletores do menu.
func TestScriptDaBarraDeMenusDoMac(t *testing.T) {
	titulo := "Central \"x\"\n</script> fim"
	s := macMenuScript(titulo)
	for _, want := range []string{`'abrir:'`, `'sair:'`, `'leu:'`, "readInBackgroundAndNotify", "checkmark.shield", "out('pronto')", "setTemplate(true)"} {
		if !strings.Contains(s, want) {
			t.Errorf("sem %s", want)
		}
	}
	first := strings.SplitN(s, "\n", 2)[0]
	if strings.ContainsRune(first, ' ') || !strings.HasPrefix(first, `const TITLE = "Central \"x\"\n`) {
		t.Fatalf("título: %s", first)
	}
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("sem node para conferir a sintaxe")
	}
	f := filepath.Join(t.TempDir(), "menu.js")
	if err := os.WriteFile(f, []byte(s), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(node, "--check", f).CombinedOutput(); err != nil {
		t.Fatalf("sintaxe: %v\n%s", err, out)
	}
}

func esperarAuxiliar(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !ok() {
		if time.Now().After(deadline) {
			t.Fatalf("esperando: %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}
