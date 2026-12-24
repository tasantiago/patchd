package askscreen

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// O FIFO <id>.ref que o logind deixa ao lado de cada sessão não é lido (ler trava até o logout).
func TestSessaoComFifo(t *testing.T) {
	dir := sessoes(t, map[string]string{"2": sessaoX11})
	if err := syscall.Mkfifo(filepath.Join(dir, "2.ref"), 0o600); err != nil {
		t.Skip("sem mkfifo:", err)
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	feito := make(chan error, 1)
	go func() {
		_, err := linuxSession(dir)
		feito <- err
	}()
	select {
	case err := <-feito:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("travou no FIFO da sessão")
	}
}

// O XAUTHORITY pelo ambiente dos processos do usuário, no /proc.
func TestXauthPeloProc(t *testing.T) {
	proc := t.TempDir()
	cookie := filepath.Join(t.TempDir(), "xauth_AbC123")
	if err := os.WriteFile(cookie, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	donos := map[string]uint32{}
	processo := func(pid string, uid uint32, env string) {
		if err := os.MkdirAll(filepath.Join(proc, pid), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(proc, pid, "environ"), []byte(env), 0o600); err != nil {
			t.Fatal(err)
		}
		donos[filepath.Join(proc, pid)] = uid
	}
	processo("10", 1001, "XAUTHORITY="+cookie+"\x00")               // de outro usuário
	processo("11", 1000, "HOME=/home/ana\x00")                      // sem a variável
	processo("12", 1000, "XAUTHORITY=/tmp/nao-existe\x00")          // arquivo que não existe
	processo("13", 1000, "DISPLAY=:3\x00XAUTHORITY="+cookie+"\x00") // este
	dono := func(p string) (uint32, bool) { u, ok := donos[p]; return u, ok }
	if d, got := procX(proc, "1000", dono); got != cookie || d != ":3" {
		t.Errorf("1000: %q %q", d, got)
	}
	if _, got := procX(proc, "1002", dono); got != "" {
		t.Errorf("1002: %q", got)
	}
	if _, got := procX(proc, "x", dono); got != "" {
		t.Errorf("uid inválido: %q", got)
	}
	// No comando: o do ambiente vem antes do GDM e do .Xauthority.
	a, r := asker(t, sessoes(t, map[string]string{"2": sessaoX11}), "/usr/bin/zenity", "/usr/sbin/runuser", cookie, "/home/u1000/.Xauthority")
	a.SessionX = func(uid string) (string, string) { return procX(proc, uid, dono) }
	if _, _, err := a.askLinux(t.Context(), "t", "x"); err != nil {
		t.Fatal(err)
	}
	// O DISPLAY do logind vale mais que o do processo; no Wayland, que não o tem, vale o do processo.
	if !slices.Contains(r.args, "DISPLAY=:1") {
		t.Errorf("o DISPLAY do X11: %q", r.args)
	}
	w, _ := asker(t, sessoes(t, map[string]string{"2": strings.ReplaceAll(sessaoX11, "TYPE=x11", "TYPE=wayland")}), "/usr/bin/zenity", "/usr/sbin/runuser", cookie)
	w.SessionX = a.SessionX
	if s, err := w.Session(); err != nil || !s.Wayland {
		t.Errorf("%+v %v", s, err)
	}
	if got := displayFromEnviron([]byte("XDISPLAY=:9\x00DISPLAY=maquina:0\x00DISPLAY=:7\x00")); got != ":7" {
		t.Errorf("DISPLAY: %q", got)
	}
	found := false
	for _, arg := range r.args {
		if arg == "XAUTHORITY="+cookie {
			found = true
		}
	}
	if !found {
		t.Errorf("sem o XAUTHORITY do ambiente: %q", r.args)
	}
}
