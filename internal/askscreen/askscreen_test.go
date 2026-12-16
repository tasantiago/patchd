package askscreen

import (
	"context"
	"errors"
	"os"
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
	// Não, prazo ou janela fechada: o zenity sai com erro, e a resposta é não.
	r.err = errors.New("exit status 1")
	if ok, _, err := a.askLinux(ctx, "t", "x"); ok || err != nil {
		t.Errorf("não: %v %v", ok, err)
	}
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
	if r.name != "/bin/launchctl" || !slices.Equal(r.args[:8], []string{"asuser", "501", "/usr/bin/sudo", "-u", "ana.souza", "/usr/bin/env", "LANG=en_US.UTF-8", "/usr/bin/osascript"}) {
		t.Fatalf("comando: %s %q", r.name, r.args)
	}
	script := r.args[len(r.args)-1]
	if !strings.HasPrefix(script, `display dialog "pede \"root\" \\ agora\nMotivo: x" with title "patchd: pedido" buttons {"Não", "Sim"} default button "Não" cancel button "Não" giving up after 60`) {
		t.Errorf("script: %s", script)
	}
	for nome, c := range map[string]struct {
		out string
		err error
	}{"prazo": {out: "button returned:, gave up:true"}, "não (cancelar)": {err: errors.New("exit status 1")}, "outro": {out: "button returned:Não, gave up:false"}} {
		r.out, r.err = c.out, c.err
		if ok, _, err := a.askDarwin(ctx, "t", "x"); ok || err != nil {
			t.Errorf("%s: %v %v", nome, ok, err)
		}
	}
	for _, u := range []string{"root", "", "loginwindow", "-x"} {
		a.ConsoleUser = func(context.Context) (string, error) { return u, nil }
		r.name = ""
		if _, _, err := a.askDarwin(ctx, "t", "x"); !errors.Is(err, ErrNoUser) || r.name != "" {
			t.Errorf("console %q: %v", u, err)
		}
	}
}
