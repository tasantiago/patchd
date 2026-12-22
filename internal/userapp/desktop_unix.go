//go:build linux || darwin

package userapp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// O navegador e as notificações do sistema, como o usuário (a Central roda na sessão dele).

// desktopCommand: o comando de abrir o endereço e o de notificar, por sistema. Variáveis para
// os testes.
var (
	openCommand   = defaultOpenCommand
	notifyCommand = defaultNotifyCommand
	runDetached   = func(ctx context.Context, argv []string) error {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, argv[0], argv[1:]...) // #nosec G204 -- caminhos fixos; o texto vai como argumento
		cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
		return cmd.Run()
	}
)

func defaultOpenCommand(u string) []string {
	if runtime.GOOS == "darwin" {
		return []string{"/usr/bin/open", u}
	}
	for _, p := range []string{"/usr/bin/xdg-open", "/usr/local/bin/xdg-open"} {
		if _, err := os.Stat(p); err == nil {
			return []string{p, u}
		}
	}
	return nil
}

func defaultNotifyCommand(title, text string) []string {
	if runtime.GOOS == "darwin" {
		return []string{"/usr/bin/osascript", "-e", "display notification " + appleText(text) + " with title " + appleText(title)}
	}
	for _, p := range []string{"/usr/bin/notify-send", "/usr/local/bin/notify-send"} {
		if _, err := os.Stat(p); err == nil {
			return []string{p, "-a", Title, "--", title, text}
		}
	}
	return nil
}

// appleText: o texto como literal do AppleScript.
func appleText(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "\r", "", "\n", " ", "\t", " ")
	return `"` + r.Replace(s) + `"`
}

// OpenURL abre o endereço no navegador padrão do usuário (xdg-open; open no Mac).
func OpenURL(u string) {
	if argv := openCommand(u); argv != nil {
		go func() { _ = runDetached(context.Background(), argv) }()
	}
}

// desktopNotify mostra o aviso nas notificações do sistema (sem o programa, nada).
func desktopNotify(ctx context.Context, title, text string) {
	if argv := notifyCommand(title, text); argv != nil {
		_ = runDetached(ctx, argv)
	}
}

// RevealFile abre a pasta do arquivo.
func RevealFile(path string) { OpenURL(filepath.Dir(path)) }
