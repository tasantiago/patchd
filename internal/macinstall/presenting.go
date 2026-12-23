package macinstall

import (
	"context"
	"fmt"
	"io"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Apresentação ou chamada com vídeo: o programa pede ao macOS que não apague a tela, e o pmset diz quem pediu. A conferência do próprio
// Installomator (INTERRUPT_DND=no) conta qualquer processo, e adiaria a atualização para sempre: por um serviço que roda por trás, sem
// janela, ou por um programa que só existe para manter a tela acesa. Aqui contam os aplicativos e o vídeo do Safari.

const (
	pmsetPath = "/usr/bin/pmset"
	psPath    = "/bin/ps"
	pgrepPath = "/usr/bin/pgrep"
	askLimit  = 30 * time.Second
	// busyLimit: a espera por uma apresentação, contada do primeiro adiamento. O Mac que mostra um painel o dia inteiro também se atualiza.
	busyLimit = 4 * time.Hour
	// busyForget: sem nova tentativa neste tempo, a próxima apresentação é outra.
	busyForget = 2 * time.Hour
)

// wait é a espera de um programa por uma apresentação.
type wait struct{ first, last time.Time }

// busy diz se a instalação deve esperar: há uma apresentação, e ela não segura este programa há mais de busyLimit.
func (e *Executor) busy(ctx context.Context, app string, run runner) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.presenting(ctx, run) {
		delete(e.waits, app)
		return false
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	w := e.waits[app]
	if w.first.IsZero() || now.Sub(w.last) > busyForget {
		w.first = now
	}
	if now.Sub(w.first) >= busyLimit {
		delete(e.waits, app)
		return false
	}
	w.last = now
	if e.waits == nil {
		e.waits = map[string]wait{}
	}
	e.waits[app] = w
	return true
}

// pid 812(Google Chrome): [0x0001] 00:12:33 NoDisplaySleepAssertion named: "Video Wake Lock"
var holdsScreen = regexp.MustCompile(`(?m)^\s*pid (\d+)\(.*\): \[0x[0-9a-fA-F]+\] \S+ (?:NoDisplaySleepAssertion|PreventUserIdleDisplaySleep) `)

// onlyAwake: os programas cujo único ofício é não deixar a tela apagar.
var onlyAwake = []string{"amphetamine", "caffeine", "keepingyouawake", "lungo", "theine", "owly", "jiggler", "jolt of caffeine"}

// presenting diz se alguém está apresentando ou numa chamada com vídeo. Sem resposta do macOS, segue como se não.
func (e *Executor) presenting(ctx context.Context, run runner) bool {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	out, _, err := run(ctx, pmsetPath, []string{"-g", "assertions"}, io.Discard)
	if err != nil {
		return false
	}
	for _, m := range holdsScreen.FindAllSubmatch(out, -1) {
		exe, _, err := run(ctx, psPath, []string{"-o", "comm=", "-p", string(m[1])}, io.Discard)
		if err == nil && presents(strings.TrimSpace(string(exe))) {
			return true
		}
	}
	return false
}

// presents: o executável é de um aplicativo que mostra algo a alguém.
func presents(exe string) bool {
	if strings.Contains(exe, "/WebKit.framework/") { // o vídeo do Safari roda num processo do sistema
		return true
	}
	app, _, ok := strings.Cut(exe, ".app/")
	return ok && !strings.HasPrefix(app, "/System/Library/") && !slices.Contains(onlyAwake, strings.ToLower(path.Base(app)))
}

var foundOpen = regexp.MustCompile(`blocking process '([^'\n]+)' found`)

// openNames: os programas abertos que fizeram o Installomator desistir.
func openNames(out []byte) (names []string) {
	for _, m := range foundOpen.FindAllSubmatch(out, -1) {
		if n := string(m[1]); !slices.Contains(names, n) {
			names = append(names, n)
		}
	}
	return names
}

// Open diz se algum dos programas continua aberto: o caminho que openApp achou, ou, pelo nome, a mesma pergunta que o Installomator faz.
func Open(ctx context.Context, names []string, run runner) (bool, error) {
	if run == nil {
		run = execRun
	}
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	for _, n := range names {
		if path.IsAbs(n) {
			if exe, err := running(ctx, n, run); exe != "" || err != nil {
				return exe != "", err
			}
			continue
		}
		_, code, err := run(ctx, pgrepPath, []string{"-x", "--", n}, io.Discard)
		switch {
		case err != nil:
			return false, err
		case code == 0:
			return true, nil
		case code != 1: // 1: nenhum
			return false, fmt.Errorf("pgrep saiu com o código %d", code)
		}
	}
	return false, nil
}
