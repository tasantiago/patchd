package askscreen

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type runFalso struct {
	name string
	args []string
	out  string
	err  error
}

func (r *runFalso) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.name, r.args = name, args
	return []byte(r.out), r.err
}

// saida: o erro do platform.ExecRunner para um programa que saiu com o código e o stderr dados
// (um *exec.ExitError de verdade, embrulhado como o runner faz).
func saida(t *testing.T, codigo int, stderr string) error {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("sem /bin/sh para gerar o código de saída")
	}
	err := exec.Command("/bin/sh", "-c", fmt.Sprintf("exit %d", codigo)).Run()
	var ee *exec.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("exit %d: %v", codigo, err)
	}
	return fmt.Errorf("/usr/sbin/runuser: %w (stderr: %s)", err, stderr)
}

func sessoes(t *testing.T, arquivos map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for n, c := range arquivos {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

const (
	sessaoX11     = "UID=1000\nUSER=ana.souza\nACTIVE=1\nSTATE=active\nREMOTE=0\nTYPE=x11\nCLASS=user\nDISPLAY=:1\nSEAT=seat0\n"
	sessaoWayland = "UID=1001\nUSER=bruno\nACTIVE=1\nSTATE=active\nREMOTE=0\nTYPE=wayland\nCLASS=user\nSEAT=seat0\n"
	sessaoSSH     = "UID=1002\nUSER=carla\nACTIVE=1\nSTATE=active\nREMOTE=1\nTYPE=tty\nCLASS=user\n"
	sessaoGreeter = "UID=120\nUSER=gdm\nACTIVE=1\nSTATE=active\nREMOTE=0\nTYPE=wayland\nCLASS=greeter\n"
	sessaoInativa = "UID=1003\nUSER=davi\nACTIVE=0\nSTATE=online\nREMOTE=0\nTYPE=x11\nCLASS=user\nDISPLAY=:0\n"
)

// A sessão de quem está na tela: só a gráfica, ativa, local e de usuário.
func TestSessaoDoLinux(t *testing.T) {
	dir := sessoes(t, map[string]string{"2": sessaoX11, "3": sessaoSSH, "c1": sessaoGreeter, "4": sessaoInativa})
	s, err := linuxSession(dir)
	if err != nil || s != (session{User: "ana.souza", UID: "1000", Display: ":1", Type: "x11"}) {
		t.Fatalf("%+v %v", s, err)
	}
	if _, err := linuxSession(sessoes(t, map[string]string{"3": sessaoSSH, "c1": sessaoGreeter, "4": sessaoInativa})); !errors.Is(err, ErrNoUser) {
		t.Errorf("sem ninguém na tela: %v", err)
	}
	for nome, c := range map[string]string{
		"usuário com hífen": strings.Replace(sessaoX11, "USER=ana.souza", "USER=-root", 1),
		"root":              strings.Replace(sessaoX11, "UID=1000", "UID=0", 1),
		"fechando":          strings.Replace(sessaoX11, "STATE=active", "STATE=closing", 1),
	} {
		if _, err := linuxSession(sessoes(t, map[string]string{"2": c})); !errors.Is(err, ErrNoUser) {
			t.Errorf("%s: aceitou (%v)", nome, err)
		}
	}
}

func asker(t *testing.T, dir string, existe ...string) (*Asker, *runFalso) {
	r := &runFalso{}
	a := &Asker{Run: r, SessionsDir: dir, RuntimeDir: "/run/user", Runuser: []string{"/usr/sbin/runuser"}, Zenity: []string{"/usr/bin/zenity"},
		Exists:      func(p string) bool { return slices.Contains(existe, p) },
		HomeOf:      func(uid string) string { return "/home/u" + uid },
		ConsoleUser: func(context.Context) (string, error) { return "ana.souza", nil },
		UIDOf:       func(string) (string, error) { return "501", nil },
	}
	return a, r
}

// O zenity como o dono da sessão, no ambiente dela, sem marcação e com "Não" como padrão.
func TestPerguntaNoLinux(t *testing.T) {
	ctx := context.Background()
	texto := `thyago pede <b>root</b> & "aspas"` + "\nMotivo: chamado 1234"
	a, r := asker(t, sessoes(t, map[string]string{"2": sessaoX11}), "/usr/bin/zenity", "/usr/sbin/runuser", "/home/u1000/.Xauthority")
	ok, who, err := a.askLinux(ctx, "patchd: pedido", texto)
	if err != nil || !ok || who != "ana.souza" || r.name != "/usr/sbin/runuser" {
		t.Fatalf("%v %q %v %s", ok, who, err, r.name)
	}
	quer := []string{"-u", "ana.souza", "--", "/usr/bin/env", "LC_ALL=C.UTF-8", "LANG=C.UTF-8", "XDG_RUNTIME_DIR=/run/user/1000",
		"DBUS_SESSION_BUS_ADDRESS=unix:path=/run/user/1000/bus", "DISPLAY=:1", "XAUTHORITY=/home/u1000/.Xauthority", "/usr/bin/zenity",
		"--question", "--no-markup", "--default-cancel", "--title", "patchd: pedido", "--text", texto, "--ok-label", "Sim", "--cancel-label", "Não",
		"--timeout", "60", "--width", "460"}
	if !slices.Equal(r.args, quer) {
		t.Errorf("argumentos:\n%q\n%q", r.args, quer)
	}
	// Não ou janela fechada (1) e o prazo (5): a resposta é não. A janela que não abriu (sem
	// acesso à tela, o runuser sem o usuário) e os outros erros não são recusa de ninguém.
	for nome, c := range map[string]struct {
		err   error
		falha bool
	}{
		"não":             {err: saida(t, 1, "")},
		"não com aviso":   {err: saida(t, 1, "Gtk-Message: GtkDialog mapped without a transient parent")},
		"prazo":           {err: saida(t, 5, "")},
		"sem tela":        {err: saida(t, 1, "(zenity:4242): Gtk-WARNING **: cannot open display: :1"), falha: true},
		"sem usuário":     {err: saida(t, 1, "runuser: user ana.souza does not exist"), falha: true},
		"erro do zenity":  {err: saida(t, 255, ""), falha: true},
		"prazo do runner": {err: errors.New("/usr/sbin/runuser: prazo de 1m15s esgotado"), falha: true},
	} {
		r.err = c.err
		ok, who, err := a.askLinux(ctx, "t", "x")
		if ok || (err != nil) != c.falha || who != "ana.souza" {
			t.Errorf("%s: %v %q %v", nome, ok, who, err)
		}
		if c.falha && !strings.Contains(err.Error(), "a janela não abriu na tela") {
			t.Errorf("%s: %v", nome, err)
		}
	}
	r.err = nil
	// Wayland: o WAYLAND_DISPLAY e o cookie do GDM; DISPLAY :0 para o XWayland.
	a, r = asker(t, sessoes(t, map[string]string{"5": sessaoWayland}), "/usr/bin/zenity", "/usr/sbin/runuser", "/run/user/1001/wayland-0",
		"/run/user/1001/gdm/Xauthority")
	if ok, who, err := a.askLinux(ctx, "t", "x"); !ok || who != "bruno" || err != nil {
		t.Fatalf("wayland: %v %q %v", ok, who, err)
	}
	for _, q := range []string{"DISPLAY=:0", "WAYLAND_DISPLAY=wayland-0", "XAUTHORITY=/run/user/1001/gdm/Xauthority", "-u", "bruno"} {
		if !slices.Contains(r.args, q) {
			t.Errorf("wayland sem %q: %q", q, r.args)
		}
	}
	// Sem zenity: não pergunta (e não usa outro programa).
	a, r = asker(t, sessoes(t, map[string]string{"2": sessaoX11}), "/usr/sbin/runuser")
	if _, _, err := a.askLinux(ctx, "t", "x"); !errors.Is(err, ErrNoDialog) || r.name != "" {
		t.Errorf("sem zenity: %v %s", err, r.name)
	}
	if a.first(a.Zenity) != "" {
		t.Error("zenity achado")
	}
	// Ninguém na tela: nada roda.
	a, r = asker(t, sessoes(t, map[string]string{"3": sessaoSSH}), "/usr/bin/zenity", "/usr/sbin/runuser")
	if _, _, err := a.askLinux(ctx, "t", "x"); !errors.Is(err, ErrNoUser) || r.name != "" {
		t.Errorf("ninguém: %v %s", err, r.name)
	}
}

// O osascript na sessão do console, com o texto escapado como literal do AppleScript.
func TestPerguntaNoMac(t *testing.T) {
	ctx := context.Background()
	a, r := asker(t, "")
	r.out = "button returned:Sim, gave up:false\n"
	texto := `pede "root" \ agora` + "\nMotivo: x"
	ok, who, err := a.askDarwin(ctx, "patchd: pedido", texto)
	if err != nil || !ok || who != "ana.souza" {
		t.Fatalf("%v %q %v", ok, who, err)
	}
	if r.name != "/bin/launchctl" || !slices.Equal(r.args[:9], []string{"asuser", "501", "/usr/bin/sudo", "-u", "ana.souza", "/usr/bin/env",
		"LC_ALL=en_US.UTF-8", "LANG=en_US.UTF-8", "/usr/bin/osascript"}) {
		t.Fatalf("comando: %s %q", r.name, r.args)
	}
	script := r.args[len(r.args)-1]
	if !strings.HasPrefix(script, `display dialog "pede \"root\" \\ agora\nMotivo: x" with title "patchd: pedido" buttons {"Não", "Sim"} default button "Não" cancel button "Não" giving up after 60`) {
		t.Errorf("script: %s", script)
	}
	for nome, c := range map[string]struct {
		out string
		err error
	}{"prazo": {out: "button returned:, gave up:true"}, "não (cancelar)": {err: saida(t, 1, "0:120: execution error: User canceled. (-128)")},
		"outro": {out: "button returned:Não, gave up:false"}} {
		r.out, r.err = c.out, c.err
		if ok, _, err := a.askDarwin(ctx, "t", "x"); ok || err != nil {
			t.Errorf("%s: %v %v", nome, ok, err)
		}
	}
	// A janela que não apareceu (sem permissão, o launchctl falhou) é erro, não recusa.
	for nome, e := range map[string]error{
		"sem permissão": saida(t, 1, "execution error: Not authorized to send Apple events to System Events. (-1743)"),
		"launchctl":     errors.New("/bin/launchctl: prazo de 1m15s esgotado"),
	} {
		r.out, r.err = "", e
		if ok, who, err := a.askDarwin(ctx, "t", "x"); ok || who != "ana.souza" || err == nil || !strings.Contains(err.Error(), "a janela não abriu") {
			t.Errorf("%s: %v %q %v", nome, ok, who, err)
		}
	}
	r.err = nil
	for _, u := range []string{"root", "", "loginwindow", "-x"} {
		a.ConsoleUser = func(context.Context) (string, error) { return u, nil }
		r.name = ""
		if _, _, err := a.askDarwin(ctx, "t", "x"); !errors.Is(err, ErrNoUser) || r.name != "" {
			t.Errorf("console %q: %v", u, err)
		}
	}
}

// O XAUTHORITY do ambiente: só caminho absoluto, sem controle.
func TestXauthDoAmbiente(t *testing.T) {
	for env, quer := range map[string]string{
		"HOME=/home/ana\x00XAUTHORITY=/tmp/xauth_AbC123\x00DISPLAY=:0\x00": "/tmp/xauth_AbC123",
		"XAUTHORITY=relativo/x\x00":                                        "",
		"XAUTHORITY=/tmp/x\ny\x00":                                         "",
		"DISPLAY=:0\x00":                                                   "",
	} {
		if got := xauthFromEnviron([]byte(env)); got != quer {
			t.Errorf("%q: %q, queria %q", env, got, quer)
		}
	}
	// O sssd e o winbind: o nome do domínio vale.
	for _, u := range []string{`EXEMPLO\ana.souza`, "ana.souza@exemplo.local"} {
		if !validUser(u) {
			t.Errorf("%s: recusado", u)
		}
	}
	for _, u := range []string{"-x", "a b", "a/b", ""} {
		if validUser(u) {
			t.Errorf("%q: aceito", u)
		}
	}
}
