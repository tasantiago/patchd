// teclas: por onde se lê o arranjo do teclado numa sessão Wayland: o servidor X do GNOME, e o próprio Wayland.
package main

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/x11"
)

func main() {
	fmt.Println("DISPLAY", os.Getenv("DISPLAY"), "XAUTHORITY", os.Getenv("XAUTHORITY"), "WAYLAND_DISPLAY", os.Getenv("WAYLAND_DISPLAY"))
	for i := range 4 {
		t0 := time.Now()
		x, err := x11.Dial(os.Getenv("DISPLAY"), os.Getenv("XAUTHORITY"))
		fmt.Println("X, vez", i, "abriu em", time.Since(t0).Round(time.Millisecond), err)
		if err == nil {
			for j := range 3 {
				l, err := x.Layout(0)
				fmt.Println("  arranjo:", len(l), "sinais; ~", l[x11.KeysymOf('~')], "^", l[x11.KeysymOf('^')], "ç", l[x11.KeysymOf('ç')], err, time.Since(t0).Round(time.Millisecond), j)
				time.Sleep(700 * time.Millisecond)
			}
			_ = x.Close()
		}
		time.Sleep(time.Second)
	}
	t0 := time.Now()
	b, err := keymap()
	fmt.Println("Wayland:", len(b), "bytes em", time.Since(t0).Round(time.Millisecond), err)
	_ = os.WriteFile("/tmp/keymap.txt", b, 0o644)
}

func msg(id uint32, op uint16, args ...any) []byte {
	var p []byte
	for _, a := range args {
		switch v := a.(type) {
		case uint32:
			p = binary.LittleEndian.AppendUint32(p, v)
		case string:
			p = binary.LittleEndian.AppendUint32(p, uint32(len(v)+1))
			p = append(p, v...)
			p = append(p, make([]byte, 4-len(v)%4)...)
		}
	}
	h := binary.LittleEndian.AppendUint32(nil, id)
	h = binary.LittleEndian.AppendUint32(h, uint32(len(p)+8)<<16|uint32(op))
	return append(h, p...)
}

func keymap() ([]byte, error) {
	w := os.Getenv("WAYLAND_DISPLAY")
	if !filepath.IsAbs(w) {
		w = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), w)
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: w, Net: "unix"})
	if err != nil {
		return nil, err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := c.Write(msg(1, 1, uint32(2))); err != nil { // get_registry
		return nil, err
	}
	var buf []byte
	var fds []int
	bound := false
	for {
		for len(buf) >= 8 {
			id, op, n := binary.LittleEndian.Uint32(buf), binary.LittleEndian.Uint16(buf[4:]), int(binary.LittleEndian.Uint16(buf[6:]))
			if n < 8 || len(buf) < n {
				break
			}
			p := buf[8:n]
			switch {
			case id == 2 && op == 0: // global
				name, l := binary.LittleEndian.Uint32(p), int(binary.LittleEndian.Uint32(p[4:]))
				if s := strings.TrimRight(string(p[8:8+l]), "\x00"); s == "wl_seat" && !bound {
					bound = true
					_, _ = c.Write(append(msg(2, 0, name, "wl_seat", uint32(1), uint32(3)), msg(3, 1, uint32(4))...)) // bind e get_keyboard
				}
			case id == 1 && op == 0:
				return nil, fmt.Errorf("o Wayland recusou: %q", p)
			case id == 4 && op == 0: // keymap
				format, size := binary.LittleEndian.Uint32(p), binary.LittleEndian.Uint32(p[4:])
				if len(fds) == 0 {
					return nil, errors.New("sem o arquivo")
				}
				f := os.NewFile(uintptr(fds[0]), "keymap")
				defer f.Close()
				b, err := io.ReadAll(io.NewSectionReader(f, 0, int64(size)))
				fmt.Println("  formato", format, "tamanho", size)
				return b, err
			}
			buf = buf[n:]
		}
		d, oob := make([]byte, 65536), make([]byte, 256)
		n, on, _, _, err := c.ReadMsgUnix(d, oob)
		if err != nil {
			return nil, err
		}
		buf = append(buf, d[:n]...)
		if on > 0 {
			ms, _ := syscall.ParseSocketControlMessage(oob[:on])
			for _, m := range ms {
				if l, err := syscall.ParseUnixRights(&m); err == nil {
					fds = append(fds, l...)
				}
			}
		}
	}
}
