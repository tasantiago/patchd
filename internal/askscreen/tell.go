package askscreen

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"
)

// O recado da TI na tela (docs/mensagem.md): a mesma sessão da pergunta, com um "OK" e mais nada.

// TellFor: quanto o recado fica na tela, se ninguém fechar.
const TellFor = 10 * time.Minute

// tellGrace: a janela que não abriu falha logo; passado isso, ela está na tela, e o agente segue
// sem esperar alguém fechar.
var tellGrace = 4 * time.Second

// linuxTell: o comando do recado, na sessão da pessoa: o zenity; sem ele, o kdialog (KDE) ou a notificação da área de trabalho. Os dois
// últimos leem marcação no texto, e a daqui sai como texto. nil: a máquina não tem nenhum. A pergunta continua só no zenity.
func (a *Asker) linuxTell(s session, title, text string) []string {
	seconds := strconv.Itoa(int(TellFor / time.Second))
	args := a.sessionArgs(s)
	if zenity := a.first(a.Zenity); zenity != "" {
		return append(args, zenity, "--info", "--no-markup", "--title", title, "--text", text, "--ok-label", "OK", "--timeout", seconds, "--width", "460")
	}
	if kdialog := a.first(a.Kdialog); kdialog != "" {
		return append(args, "/usr/bin/timeout", seconds, kdialog, "--title", title, "--msgbox", strings.NewReplacer("<", "‹", ">", "›").Replace(text))
	}
	if notify := a.first(a.Notify); notify != "" {
		return append(args, notify, "--urgency=critical", "--app-name=patchd", title, strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(text))
	}
	return nil
}

// told: a janela abriu, e a pessoa a fechou no X ou o prazo acabou. A que nem abriu diz por que no stderr.
func told(err error) bool {
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		return false
	}
	switch ee.ExitCode() {
	case 124: // o prazo, pelo timeout
		return true
	case 1, 2, 5:
		_, why, _ := strings.Cut(err.Error(), "(stderr: ") // o runner põe o nome do programa na frente
		for _, s := range []string{"annot open display", "connect to display", "runuser:", "GDBus.Error"} {
			if strings.Contains(why, s) {
				return false
			}
		}
		return true
	}
	return false
}

func darwinTell(title, text string) string {
	return fmt.Sprintf(`display dialog %s with title %s buttons {"OK"} default button "OK" giving up after %d with icon note`, appleString(text), appleString(title), int(TellFor/time.Second))
}

// show roda a janela sem esperar que a fechem. A que falha nos primeiros segundos não abriu.
func (a *Asker) show(ctx context.Context, name string, args []string, closed func(error) bool) error {
	done := make(chan error, 1)
	// Fora do contexto de quem chamou: a janela continua depois do job.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), TellFor+30*time.Second)
	go func() {
		defer cancel()
		_, err := a.Run.Run(wctx, name, args...)
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil && !closed(err) {
			return fmt.Errorf("a janela não abriu na tela: %w", err)
		}
		return nil
	case <-time.After(tellGrace):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (a *Asker) tellLinux(ctx context.Context, title, text string) (string, error) {
	s, err := linuxSession(a.SessionsDir)
	if err != nil {
		return "", err
	}
	args, runuser := a.linuxTell(s, title, text), a.first(a.Runuser)
	switch {
	case args == nil:
		return s.User, ErrNoDialog
	case runuser == "":
		return s.User, errors.New("a máquina não tem o runuser (util-linux)")
	}
	return s.User, a.show(ctx, runuser, args, told)
}

func (a *Asker) tellDarwin(ctx context.Context, title, text string) (string, error) {
	user, err := a.ConsoleUser(ctx)
	if err != nil {
		return "", err
	}
	if user == "" || user == "root" || user == "loginwindow" || !validUser(user) {
		return "", ErrNoUser
	}
	uid, err := a.UIDOf(user)
	if err != nil || !validUID(uid) {
		return user, fmt.Errorf("o usuário da tela (%s) sem UID: %v", user, err)
	}
	return user, a.show(ctx, "/bin/launchctl", []string{"asuser", uid, "/usr/bin/sudo", "-u", user, "/usr/bin/env",
		"LC_ALL=en_US.UTF-8", "LANG=en_US.UTF-8", "/usr/bin/osascript", "-e", darwinTell(title, text)}, func(err error) bool { return strings.Contains(err.Error(), "(-128)") })
}
