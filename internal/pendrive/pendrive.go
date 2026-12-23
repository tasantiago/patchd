// Package pendrive diz por que o pen drive não aparece: se o computador o vê, onde ele está, se dá para ler e se a TI o
// bloqueia. É para "O pen drive não aparece" da Central (docs/resolver.md), com a conta da própria pessoa. Nenhum arquivo
// é lido, e nada sai do computador.
package pendrive

import (
	"context"
	"encoding/binary"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/texto"
)

// O que impede de usar um aparelho que o computador vê.
const (
	Closed = "fechado"  // ninguém o abriu: sem letra no Windows, sem pasta no Linux
	Unread = "ilegivel" // não tem um formato que o sistema leia, ou estragou
	Sealed = "cifrado"  // está protegido por senha (BitLocker)
)

// Drive é um pen drive ou disco USB ligado agora.
type Drive struct {
	Name    string // "Kingston DataTraveler 3.0"
	At      string // E:\ ou /media/ana/PEN; vazio: em lugar nenhum
	Trouble string
}

// State é o que o computador diz.
type State struct {
	Read    bool // deu para ler
	Remote  bool // a sessão é de longe
	Blocked bool // a TI não permite pen drives aqui
	NoWrite bool // a TI só deixa ler
	Drives  []Drive
}

const (
	limit     = 10 * time.Second
	maxDrives = 8
)

// Read olha o que está ligado, sem abrir nenhum arquivo.
func Read(ctx context.Context) State {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	s := read(ctx)
	for i := range s.Drives {
		d := &s.Drives[i]
		if d.Name = texto.Clip(strings.Join(strings.Fields(texto.Clean(d.Name)), " "), 60); d.Name == "" {
			d.Name = "sem nome"
		}
	}
	s.Drives = s.Drives[:min(len(s.Drives), maxDrives)]
	return s
}

// describe lê o STORAGE_DEVICE_DESCRIPTOR: por onde está ligado, o fabricante e o modelo.
func describe(b []byte) (bus uint32, name string) {
	if len(b) < 32 {
		return 0, ""
	}
	text := func(at int) string {
		o := int(binary.LittleEndian.Uint32(b[at:]))
		if o == 0 || o >= len(b) {
			return ""
		}
		s := b[o:]
		if i := slices.Index(s, 0); i >= 0 {
			s = s[:i]
		}
		return strings.TrimSpace(string(s))
	}
	return binary.LittleEndian.Uint32(b[28:]), strings.TrimSpace(text(12) + " " + text(16))
}
