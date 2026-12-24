package askscreen

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
)

type runLento struct{ solta chan struct{} }

func (r runLento) Run(ctx context.Context, _ string, _ ...string) ([]byte, error) {
	select {
	case <-r.solta:
	case <-ctx.Done():
	}
	return nil, ctx.Err()
}

// O recado: a sessão de quem está na tela, só com OK, sem marcação; não espera fecharem; a janela
// que não abriu é erro; sem ninguém na tela, ErrNoUser.
func TestRecadoNaTela(t *testing.T) {
	defer func(d time.Duration) { tellGrace = d }(tellGrace)
	tellGrace = 30 * time.Millisecond
	ctx := t.Context()
	a, r := asker(t, sessoes(t, map[string]string{"2": sessaoX11}), "/usr/bin/zenity", "/usr/sbin/runuser")
	who, err := a.tellLinux(ctx, "TI", `<b>"oi"</b>`)
	if err != nil || who != "ana.souza" || r.name != "/usr/sbin/runuser" || !slices.Contains(r.args, "--info") || !slices.Contains(r.args, "--no-markup") ||
		!slices.Contains(r.args, `<b>"oi"</b>`) || slices.Contains(r.args, "--question") || slices.Contains(r.args, "Sim") || !slices.Contains(r.args, "DISPLAY=:1") {
		t.Fatalf("%q %v %q", who, err, r.args)
	}
	r.err = saida(t, 1, "")
	if _, err := a.tellLinux(ctx, "TI", "oi"); err != nil {
		t.Errorf("fechada no X: %v", err)
	}
	r.err = saida(t, 1, "cannot open display: :1")
	if _, err := a.tellLinux(ctx, "TI", "oi"); err == nil {
		t.Error("não abriu")
	}
	lento := runLento{make(chan struct{})}
	a.Run = lento
	inicio := time.Now()
	if _, err := a.tellLinux(ctx, "TI", "oi"); err != nil || time.Since(inicio) > 5*time.Second {
		t.Errorf("esperou fechar: %v", err)
	}
	close(lento.solta)
	if _, err := (&Asker{SessionsDir: sessoes(t, map[string]string{"3": sessaoSSH})}).tellLinux(ctx, "TI", "oi"); !errors.Is(err, ErrNoUser) {
		t.Errorf("ninguém: %v", err)
	}
	// Sem o zenity: o kdialog do KDE; sem ele, a notificação. O texto não vira marcação em nenhum.
	a, r = asker(t, sessoes(t, map[string]string{"2": sessaoX11}), "/usr/bin/kdialog", "/usr/bin/notify-send", "/usr/sbin/runuser")
	a.Kdialog, a.Notify = []string{"/usr/bin/kdialog"}, []string{"/usr/bin/notify-send"}
	if _, err := a.tellLinux(ctx, "TI", `<b>"oi" & tchau</b>`); err != nil || !slices.Equal(r.args[len(r.args)-7:], []string{"/usr/bin/timeout", "600", "/usr/bin/kdialog", "--title", "TI", "--msgbox", `‹b›"oi" & tchau‹/b›`}) {
		t.Errorf("pelo KDE: %v %q", err, r.args)
	}
	for codigo, texto := range map[int]string{124: "", 1: "", 2: ""} {
		if r.err = saida(t, codigo, texto); func() error { _, err := a.tellLinux(ctx, "TI", "oi"); return err }() != nil {
			t.Errorf("fechada com %d", codigo)
		}
	}
	for codigo, texto := range map[int]string{134: "qt.qpa.xcb: could not connect to display :1", 1: "runuser: user ana does not exist", 127: ""} {
		if r.err = saida(t, codigo, texto); func() error { _, err := a.tellLinux(ctx, "TI", "oi"); return err }() == nil {
			t.Errorf("não abriu, com %d", codigo)
		}
	}
	a.Kdialog, r.err = nil, nil
	if _, err := a.tellLinux(ctx, "TI", `<b>"oi" & tchau</b>`); err != nil || !slices.Equal(r.args[len(r.args)-5:], []string{"/usr/bin/notify-send", "--urgency=critical", "--app-name=patchd", "TI", `&lt;b&gt;"oi" &amp; tchau&lt;/b&gt;`}) {
		t.Errorf("como notificação: %v %q", err, r.args)
	}
	r.err = saida(t, 1, "GDBus.Error:org.freedesktop.DBus.Error.ServiceUnknown: ninguém mostra notificação aqui")
	if _, err := a.tellLinux(ctx, "TI", "oi"); err == nil {
		t.Error("a notificação que ninguém mostrou passa por mostrada")
	}
	a.Notify = nil
	if _, err := a.tellLinux(ctx, "TI", "oi"); !errors.Is(err, ErrNoDialog) {
		t.Errorf("sem nada: %v", err)
	}

	m, r := asker(t, "")
	if who, err := m.tellDarwin(ctx, "TI", "a \"b\"\nc"); err != nil || who != "ana.souza" || !strings.Contains(r.args[len(r.args)-1], `display dialog "a \"b\"\nc" with title "TI" buttons {"OK"}`) {
		t.Errorf("mac: %v %q", err, r.args)
	}
	m.ConsoleUser = func(context.Context) (string, error) { return "root", nil }
	if _, err := m.tellDarwin(ctx, "TI", "oi"); !errors.Is(err, ErrNoUser) {
		t.Errorf("tela de login: %v", err)
	}
}
