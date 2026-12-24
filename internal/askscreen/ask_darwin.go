package askscreen

import (
	"context"
	"os/exec"
	"strings"
	"time"
)

// Ask mostra a pergunta na tela de quem está no console e devolve se a resposta foi Sim e
// quem estava lá.
func (a *Asker) Ask(ctx context.Context, title, text string) (bool, string, error) {
	return a.askDarwin(ctx, title, text)
}

// Available: o macOS sempre tem o osascript.
func (a *Asker) Available() bool { return a.Exists("/usr/bin/osascript") }

// CanTell diz se a máquina tem como mostrar um recado.
func (a *Asker) CanTell() bool { return a.Available() }

func homeOf(string) string { return "" }

// consoleUser: o dono do /dev/console (root: a tela de login).
func consoleUser(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "/usr/bin/stat", "-f", "%Su", "/dev/console").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

// uidOf: o UID pelo id -u (lê o diretório do sistema: contas locais e do domínio).
func uidOf(name string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// #nosec G204 -- programa fixo; name passou por validUser (sem "-" no começo)
	b, err := exec.CommandContext(ctx, "/usr/bin/id", "-u", name).Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(b)), nil
}

func sessionX(string) (string, string) { return "", "" }

// Tell mostra um recado na tela de quem está no console, sem esperar que o fechem.
func (a *Asker) Tell(ctx context.Context, title, text string) (string, error) {
	return a.tellDarwin(ctx, title, text)
}
