package mutter

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/tasantiago/patchd/internal/x11"
)

// waylandDeMentira atende um programa: conta o que há na sessão e, a quem pede o teclado, o manda como o de verdade, num arquivo já aberto.
func waylandDeMentira(t *testing.T, responde func(c *net.UnixConn, teclado int)) {
	t.Helper()
	dir := t.TempDir()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "wayland-7"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	t.Setenv("XDG_RUNTIME_DIR", dir)
	t.Setenv("WAYLAND_DISPLAY", "wayland-7")
	f, err := os.Create(filepath.Join(dir, "teclado"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = f.Close() })
	if _, err := io.WriteString(f, teclado46+"\x00"); err != nil {
		t.Fatal(err)
	}
	go func() {
		for {
			c, err := l.AcceptUnix()
			if err != nil {
				return
			}
			if m := pedido(c); m != nil && binary.NativeEndian.Uint32(m) == 1 {
				responde(c, int(f.Fd())) // #nosec G115 -- um descritor
			}
			_ = c.Close()
		}
	}()
}

// pedido lê um pedido inteiro do programa.
func pedido(c io.Reader) []byte {
	m := make([]byte, 8)
	if _, err := io.ReadFull(c, m); err != nil {
		return nil
	}
	m = append(m, make([]byte, int(binary.NativeEndian.Uint32(m[4:])>>16)-8)...)
	if _, err := io.ReadFull(c, m[8:]); err != nil {
		return nil
	}
	return m
}

func TestTecladoPeloWayland(t *testing.T) {
	anuncia := append(waylandMsg(2, 0, uint32(1), "wl_compositor", uint32(6)), waylandMsg(2, 0, uint32(9), "wl_seat", uint32(9))...)
	waylandDeMentira(t, func(c *net.UnixConn, teclado int) {
		_, _ = c.Write(anuncia[:21]) // uma mensagem pode chegar partida
		_, _ = c.Write(anuncia[21:])
		if m := pedido(c); string(m[8:]) != string(waylandMsg(0, 0, uint32(9), "wl_seat", uint32(1), uint32(3))[8:]) {
			t.Errorf("o pedido do teclado e do mouse: %q", m)
		}
		if m := pedido(c); binary.NativeEndian.Uint32(m) != 3 || binary.NativeEndian.Uint32(m[4:])&0xffff != 1 {
			t.Errorf("o pedido do teclado: %q", m)
		}
		_, _ = c.Write(waylandMsg(3, 0, uint32(3)))
		_, _, _ = c.WriteMsgUnix(waylandMsg(4, 0, uint32(1), uint32(len(teclado46)+1)), syscall.UnixRights(teclado), nil) // #nosec G115 -- texto do teste
	})
	texto, err := waylandKeymap()
	if err != nil || texto != teclado46 {
		t.Fatalf("%v %d bytes", err, len(texto))
	}
	// Sem o gsettings, vale a primeira disposição.
	if m := currentLayout(context.Background()); m['^'] != 3 || m[';'] != 0 || len(m) < 10 {
		t.Errorf("%v", m)
	}
}

// Um Wayland que recusa, que mente no tamanho ou que não manda o arquivo não vale, e não prende.
func TestTecladoPeloWaylandQueFalha(t *testing.T) {
	anuncia := waylandMsg(2, 0, uint32(9), "wl_seat", uint32(9))
	for nome, c := range map[string]struct {
		manda []byte
		diz   string
	}{
		"recusa":       {waylandMsg(1, 0, uint32(3), uint32(0), "não"), "recusou"},
		"sem arquivo":  {waylandMsg(4, 0, uint32(1), uint32(10)), "não mandou"},
		"ilegível":     {[]byte{4, 0, 0, 0, 0, 0, 1, 0}, "ilegível"},
		"some no meio": {nil, "EOF"},
	} {
		t.Run(nome, func(t *testing.T) {
			waylandDeMentira(t, func(s *net.UnixConn, _ int) {
				_, _ = s.Write(anuncia)
				pedido(s)
				pedido(s)
				_, _ = s.Write(c.manda)
			})
			if _, err := waylandKeymap(); err == nil || !strings.Contains(err.Error(), c.diz) {
				t.Errorf("%v", err)
			}
		})
	}
	t.Setenv("WAYLAND_DISPLAY", "")
	t.Setenv("DISPLAY", "")
	if _, err := waylandKeymap(); err == nil {
		t.Error("sem Wayland")
	}
	if m := currentLayout(context.Background()); m != nil {
		t.Errorf("sem nada a quem perguntar, não se sabe: %v", m)
	}
	var _ map[x11.Keysym]int = parseKeymap(teclado50, 0)
}
