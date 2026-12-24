//go:build linux || darwin

package linuxfacts

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Ao lado de cada sessão, o logind deixa um canal, o <id>.ref. Ler um canal espera para sempre: o agente parava no primeiro check-in de todo
// Linux com alguém na conta.
func TestOsCanaisDoLogindNaoPrendemALeitura(t *testing.T) {
	raiz := t.TempDir()
	sessoes := filepath.Join(raiz, "run/systemd/sessions")
	if err := os.MkdirAll(sessoes, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sessoes, "4"), []byte("UID=1000\nCLASS=user\nTYPE=x11\nACTIVE=1\nDESKTOP=xfce\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, nome := range []string{"run/systemd/sessions/4.ref", "run/systemd/sessions/5", "etc/os-release"} { // e em qualquer outro lugar
		p := filepath.Join(raiz, nome)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Skip("sem canais neste disco:", err)
		}
		c, err := os.OpenFile(p, os.O_RDWR, 0) // aberto dos dois lados, como o logind e a sessão o deixam
		if err != nil {
			t.Fatal(err)
		}
		defer c.Close()
	}
	r := &Reader{Root: os.DirFS(raiz), Now: time.Now}
	lido := make(chan *protocol.LinuxState, 1)
	go func() { lido <- r.State(t.Context()) }()
	select {
	case s := <-lido:
		if s.Desktop != "Xfce" || s.Display != protocol.LinuxX11 {
			t.Errorf("%+v", s)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("a leitura prendeu num canal")
	}
}
