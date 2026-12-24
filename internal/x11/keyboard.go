package x11

import (
	"errors"
	"strings"
)

// O teclado da sessão, como o servidor X o conhece: as disposições, a de agora, e o que um atalho apertado sem querer liga. Vale em qualquer
// área de trabalho com X11; no Wayland, quem sabe é o próprio ambiente gráfico.

// Os recursos do teclado (XKB): o que está ligado vem em Keyboard.On.
const (
	SlowKeys   uint32 = 1 << 1 // ignora o toque rápido
	BounceKeys uint32 = 1 << 2 // ignora o toque repetido
	StickyKeys uint32 = 1 << 3 // Shift, Ctrl e Alt ficam presos
	MouseKeys  uint32 = 1 << 4 // o teclado numérico move o ponteiro
)

const everyKeyboard = 0x100 // o teclado da sessão, o que junta todos

// Keyboard é o estado de agora.
type Keyboard struct {
	Layouts []string // "br", "us+intl", na ordem em que se troca entre elas
	Now     int
	Caps    bool
	On      uint32
}

func (x *Conn) xkb() (byte, error) {
	var version body
	version.u16(1, 0)
	op, err := x.extension("XKEYBOARD", version)
	if err == nil && op == 0 {
		err = errors.New("o servidor X não diz as disposições do teclado (sem a extensão XKEYBOARD)")
	}
	return op, err
}

// KeyboardState lê o teclado da sessão.
func (x *Conn) KeyboardState() (k Keyboard, err error) {
	op, err := x.xkb()
	if err != nil {
		return k, err
	}
	const getState, getControls = 4, 6
	var b body
	b.u16(everyKeyboard, 0)
	p, err := x.call(op, getState, b)
	if err != nil {
		return k, err
	}
	const lockMask = 2
	k.Caps, k.Now = p[11]&lockMask != 0, int(p[12])
	if p, err = x.call(op, getControls, b); err != nil {
		return k, err
	}
	if len(p) < 60 {
		return k, errors.New("o servidor X mandou um teclado ilegível")
	}
	k.On = le.Uint32(p[56:]) & (SlowKeys | BounceKeys | StickyKeys | MouseKeys)
	rules, err := x.rootText("_XKB_RULES_NAMES")
	if err != nil {
		return k, err
	}
	if k.Layouts = parseRules(rules); k.Now >= len(k.Layouts) {
		k.Now = 0
	}
	return k, nil
}

// rootText lê um texto da janela raiz; vazio: ela não o tem.
func (x *Conn) rootText(name string) (string, error) {
	var b body
	b.u16(uint16(len(name)), 0) // #nosec G115 -- nomes fixos
	b.pad([]byte(name))
	p, err := x.call(opInternAtom, 1, b)
	if err != nil {
		return "", err
	}
	atom := le.Uint32(p[8:])
	if atom == 0 {
		return "", nil
	}
	b = nil
	b.u32(x.s.root, atom, 0, 0, 1024)
	if p, err = x.call(opGetProperty, 0, b); err != nil {
		return "", err
	}
	n := int(le.Uint32(p[16:]))
	if p[1] != 8 || n > len(p)-32 { // de um byte por letra
		return "", nil
	}
	return string(p[32 : 32+n]), nil
}

// parseRules lê o _XKB_RULES_NAMES, com um zero depois de cada parte: "evdev", "abnt2", "br,us", ",intl", "grp:alt_shift_toggle".
func parseRules(s string) (out []string) {
	p := strings.Split(s, "\x00")
	if len(p) < 4 || p[2] == "" {
		return nil
	}
	variants := strings.Split(p[3], ",")
	for i, l := range strings.Split(p[2], ",") {
		if i < len(variants) && variants[i] != "" {
			l += "+" + variants[i]
		}
		out = append(out, l)
	}
	return out[:min(len(out), 4)] // o X não tem mais que quatro
}

// UseLayout troca a disposição em uso.
func (x *Conn) UseLayout(n int) error {
	op, err := x.xkb()
	if err != nil {
		return err
	}
	const latchLockState = 5
	var b body
	b.u16(everyKeyboard)
	b.u8(0, 0, 1, byte(n), 0, 0, 0, 0) // #nosec G115 -- de 0 a 3
	b.u16(0)
	if err := x.send(op, latchLockState, b); err != nil {
		return err
	}
	return x.sync()
}

// TurnOff desliga recursos do teclado.
func (x *Conn) TurnOff(which uint32) error {
	op, err := x.xkb()
	if err != nil {
		return err
	}
	const setControls = 7
	var b body
	b.u16(everyKeyboard)
	b.u8(make([]byte, 18)...)
	b.u32(which, 0, 0) // quais, desligados, e nenhum outro ajuste
	b.u8(make([]byte, 64)...)
	if err := x.send(op, setControls, b); err != nil {
		return err
	}
	return x.sync()
}
