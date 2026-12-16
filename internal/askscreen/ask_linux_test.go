package askscreen

import (
	"os"
	"path/filepath"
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
	processo("13", 1000, "DISPLAY=:0\x00XAUTHORITY="+cookie+"\x00") // este
	dono := func(p string) (uint32, bool) { u, ok := donos[p]; return u, ok }
	if got := procXauth(proc, "1000", dono); got != cookie {
		t.Errorf("1000: %q", got)
	}
	if got := procXauth(proc, "1002", dono); got != "" {
		t.Errorf("1002: %q", got)
	}
	if got := procXauth(proc, "x", dono); got != "" {
		t.Errorf("uid inválido: %q", got)
	}
	// No comando: o do ambiente vem antes do GDM e do .Xauthority.
	a, r := asker(t, sessoes(t, map[string]string{"2": sessaoX11}), "/usr/bin/zenity", "/usr/sbin/runuser", cookie, "/home/u1000/.Xauthority")
	a.SessionXauth = func(uid string) string { return procXauth(proc, uid, dono) }
	if _, _, err := a.askLinux(t.Context(), "t", "x"); err != nil {
		t.Fatal(err)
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
