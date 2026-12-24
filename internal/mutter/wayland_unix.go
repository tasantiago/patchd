//go:build unix

package mutter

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
)

// waylandTime: o Wayland responde em milissegundos; maxKeymap, bem mais que o maior teclado.
const (
	waylandTime = 3 * time.Second
	maxKeymap   = 4 << 20
)

// waylandKeymap pede ao Wayland o teclado da pessoa. Ele o manda a qualquer programa da sessão, sem janela. O que não conta a quem não tem janela é
// qual das disposições está em uso.
func waylandKeymap() (string, error) {
	path := os.Getenv("WAYLAND_DISPLAY")
	if path == "" {
		return "", errors.New("a sessão não é Wayland")
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(os.Getenv("XDG_RUNTIME_DIR"), path)
	}
	c, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return "", err
	}
	defer c.Close()
	_ = c.SetDeadline(time.Now().Add(waylandTime))
	const (
		display, registry, seat, keyboard     = 1, 2, 3, 4 // o primeiro já existe; os outros são os números que este programa dá
		getRegistry, bind, getKeyboard        = 1, 0, 1    // os pedidos
		displayError, registryGlobal, keymapE = 0, 0, 0    // o que chega
	)
	if _, err := c.Write(waylandMsg(display, getRegistry, uint32(registry))); err != nil {
		return "", err
	}
	var buf []byte
	var fds []int
	defer func() {
		for _, fd := range fds {
			_ = syscall.Close(fd)
		}
	}()
	asked := false
	for {
		for len(buf) >= 8 {
			from, op, size := binary.NativeEndian.Uint32(buf), binary.NativeEndian.Uint32(buf[4:])&0xffff, int(binary.NativeEndian.Uint32(buf[4:])>>16)
			if size < 8 {
				return "", errors.New("o Wayland mandou uma mensagem ilegível")
			}
			if len(buf) < size {
				break
			}
			body := buf[8:size]
			buf = buf[size:]
			switch {
			case from == display && op == displayError:
				return "", fmt.Errorf("o Wayland recusou: %q", body)
			case from == registry && op == registryGlobal && len(body) > 8 && !asked:
				if name, _, _ := strings.Cut(string(body[8:]), "\x00"); name == "wl_seat" {
					asked = true
					ask := waylandMsg(registry, bind, binary.NativeEndian.Uint32(body), "wl_seat", uint32(1), uint32(seat))
					if _, err := c.Write(append(ask, waylandMsg(seat, getKeyboard, uint32(keyboard))...)); err != nil {
						return "", err
					}
				}
			case from == keyboard && op == keymapE && len(body) >= 8:
				size := binary.NativeEndian.Uint32(body[4:])
				if len(fds) == 0 || size > maxKeymap {
					return "", errors.New("o Wayland não mandou o teclado")
				}
				f := os.NewFile(uintptr(fds[0]), "teclado") // #nosec G115 -- um descritor que o núcleo acabou de dar
				fds = fds[1:]
				defer f.Close()
				b, err := io.ReadAll(io.NewSectionReader(f, 0, int64(size)))
				return strings.TrimRight(string(b), "\x00"), err
			}
		}
		data, side := make([]byte, 32<<10), make([]byte, 256)
		n, sideN, _, _, err := c.ReadMsgUnix(data, side)
		if err != nil {
			return "", err
		}
		if n == 0 {
			return "", io.ErrUnexpectedEOF
		}
		buf = append(buf, data[:n]...)
		msgs, _ := syscall.ParseSocketControlMessage(side[:sideN])
		for i := range msgs {
			if l, err := syscall.ParseUnixRights(&msgs[i]); err == nil {
				fds = append(fds, l...)
			}
		}
	}
}

// waylandMsg monta um pedido: a quem, qual, e os campos (número ou texto).
func waylandMsg(to, op uint32, fields ...any) []byte {
	m := make([]byte, 8)
	for _, f := range fields {
		switch v := f.(type) {
		case uint32:
			m = binary.NativeEndian.AppendUint32(m, v)
		case string:
			m = binary.NativeEndian.AppendUint32(m, uint32(len(v)+1)) // #nosec G115 -- textos fixos e curtos
			m = append(append(m, v...), make([]byte, 4-len(v)%4)...)  // o zero do fim, até completar quatro
		}
	}
	binary.NativeEndian.PutUint32(m, to)
	binary.NativeEndian.PutUint32(m[4:], uint32(len(m))<<16|op) // #nosec G115 -- idem
	return m
}
