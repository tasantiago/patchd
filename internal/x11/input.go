package x11

import (
	"cmp"
	"errors"
	"image"
	"slices"
	"time"
	"unicode"
)

// Os botões do mouse no X: a roda são cliques do quarto e do quinto.
const (
	ButtonLeft  = 1
	ButtonRight = 3
	wheelUp     = 4
	wheelDown   = 5
)

// Os eventos que o XTEST imita.
const (
	keyPress      = 2
	keyRelease    = 3
	buttonPress   = 4
	buttonRelease = 5
	motionNotify  = 6
)

// Uma tecla de cada vez, com um respiro: há programa que perde as que chegam juntas.
var keyPause = 4 * time.Millisecond

// remapPause: o tempo de os programas ficarem sabendo de uma tecla que mudou de letra.
var remapPause = 120 * time.Millisecond

// fake imita um evento do teclado ou do mouse, como se a pessoa o fizesse.
func (x *Conn) fake(kind, detail byte, at image.Point) error {
	var version body
	version.u8(2, 0)
	version.u16(2)
	op, err := x.extension("XTEST", version)
	if err != nil {
		return err
	}
	if op == 0 {
		return errors.New("esta sessão não deixa mexer no mouse nem no teclado (sem a extensão XTEST)")
	}
	const fakeInput = 2
	var b body
	b.u8(kind, detail, 0, 0)
	b.u32(0, 0, 0, 0) // agora, na tela em que o ponteiro está
	b.i16(at.X, at.Y)
	b.u32(0, 0)
	return x.send(op, fakeInput, b)
}

// Click põe o ponteiro no lugar e clica. times: 2 é o duplo.
func (x *Conn) Click(at image.Point, button byte, times int) error {
	err := x.fake(motionNotify, 0, at)
	for range times {
		err = errors.Join(err, x.fake(buttonPress, button, image.Point{}), x.fake(buttonRelease, button, image.Point{}))
	}
	return errors.Join(err, x.sync())
}

// Scroll rola: para cima, com n positivo.
func (x *Conn) Scroll(n int) error {
	button := byte(wheelUp)
	if n < 0 {
		button, n = wheelDown, -n
	}
	var err error
	for range n {
		err = errors.Join(err, x.fake(buttonPress, button, image.Point{}), x.fake(buttonRelease, button, image.Point{}))
	}
	return errors.Join(err, x.sync())
}

// Keysym é uma tecla pelo que ela quer dizer, e não pelo lugar dela no teclado.
type Keysym uint32

// As teclas sem letra.
const (
	KeyBackSpace Keysym = 0xff08
	KeyTab       Keysym = 0xff09
	KeyReturn    Keysym = 0xff0d
	KeyEscape    Keysym = 0xff1b
	KeyHome      Keysym = 0xff50
	KeyLeft      Keysym = 0xff51
	KeyUp        Keysym = 0xff52
	KeyRight     Keysym = 0xff53
	KeyDown      Keysym = 0xff54
	KeyPageUp    Keysym = 0xff55
	KeyPageDown  Keysym = 0xff56
	KeyEnd       Keysym = 0xff57
	KeyF1        Keysym = 0xffbe
	KeyShift     Keysym = 0xffe1
	KeyControl   Keysym = 0xffe3
	KeyCapsLock  Keysym = 0xffe5
	KeyLevel3    Keysym = 0xfe03 // o AltGr
	KeyAlt       Keysym = 0xffe9
	KeySuper     Keysym = 0xffeb
	KeyDelete    Keysym = 0xffff
)

// KeysymOf: as letras do Latin-1 são o próprio número; as outras, o do Unicode com uma marca.
func KeysymOf(r rune) Keysym {
	if r >= 0x20 && r <= 0x7e || r >= 0xa0 && r <= 0xff {
		return Keysym(r) // #nosec G115 -- entre 0x20 e 0xff
	}
	return 0x01000000 | Keysym(r) // #nosec G115 -- uma letra do Unicode nunca é negativa
}

// keyboard é o que cada tecla do teclado de agora escreve.
type keyboard struct {
	min   byte
	per   int // quantos símbolos por tecla
	syms  []Keysym
	group int // a disposição em uso, para quem tem mais de uma
	caps  bool
}

func (k keyboard) row(i int) []Keysym { return k.syms[i*k.per : (i+1)*k.per] }

func (x *Conn) keyboard() (k keyboard, err error) {
	var b body
	b.u8(x.s.minKey, x.s.maxKey-x.s.minKey+1, 0, 0)
	p, err := x.call(opGetKeyMapping, 0, b)
	if err != nil {
		return k, err
	}
	k.min, k.per = x.s.minKey, int(p[1])
	for i := 32; i+3 < len(p); i += 4 {
		k.syms = append(k.syms, Keysym(le.Uint32(p[i:])))
	}
	if k.per < 1 || len(k.syms)/k.per < 1 {
		return k, errors.New("o servidor X não disse as teclas do teclado")
	}
	b = nil
	b.u32(x.s.root)
	if p, err = x.call(opQueryPointer, 0, b); err != nil {
		return k, err
	}
	const lockMask = 2
	state := le.Uint16(p[24:])
	k.caps, k.group = state&lockMask != 0, int(state>>13&3)
	return k, nil
}

// Layout diz o que as teclas escrevem numa das disposições do teclado (a primeira é a 0), e com o quê: 0, a tecla sozinha; 1, com o Shift; 2, com
// o AltGr; 3, com os dois. Um sinal que está em duas teclas vale na primeira, que é a que o GNOME aperta.
func (x *Conn) Layout(group int) (map[Keysym]int, error) {
	op, err := x.xkb()
	if err != nil {
		return nil, err
	}
	const getMap, symbols = 8, 2
	var b body
	b.u16(everyKeyboard, symbols, 0) // os símbolos, de todas as teclas
	b.u8(make([]byte, 18)...)
	p, err := x.call(op, getMap, b)
	if err != nil {
		return nil, err
	}
	return parseLayout(p, group)
}

// parseLayout lê a resposta do XkbGetMap: de cada tecla, quantas disposições ela tem, quantos símbolos cabem em cada uma, e os símbolos.
func parseLayout(p []byte, group int) (map[Keysym]int, error) {
	const head, keyHead = 40, 8
	bad := errors.New("o servidor X mandou um teclado ilegível")
	if len(p) < head {
		return nil, bad
	}
	out := map[Keysym]int{}
	at := head
	for range int(p[20]) {
		if at+keyHead > len(p) {
			return nil, bad
		}
		groups, width, n := int(p[at+4]&0x0f), int(p[at+5]), int(le.Uint16(p[at+6:]))
		at += keyHead
		if at+n*4 > len(p) || groups*width > n {
			return nil, bad
		}
		if groups > 0 { // uma tecla com menos disposições que o teclado dá a volta
			for level := range width {
				s := Keysym(le.Uint32(p[at+(group%groups*width+level)*4:]))
				if _, ok := out[s]; s != 0 && !ok {
					out[s] = level
				}
			}
		}
		at += n * 4
	}
	return out, nil
}

// find acha a tecla que escreve s, sozinha ou com o Shift. Só na primeira disposição: noutra em uso, ela escreveria outra coisa.
func (k keyboard) find(s Keysym) (code byte, shift, ok bool) {
	for level := range min(k.per, 2) {
		for i := range len(k.syms) / k.per {
			row := k.row(i)
			alone := level == 1 && row[1] == 0 && row[0] != 0 && row[0] < 0x100 && Keysym(unicode.ToUpper(rune(row[0]))) == s && row[0] != s // #nosec G115 -- abaixo de 256
			if row[level] == s || alone {
				return k.min + byte(i), level == 1, true // #nosec G115 -- até 255 teclas
			}
		}
	}
	return 0, false, false
}

// free: as teclas que não escrevem nada, a última primeiro.
func (k keyboard) free() (out []byte) {
	for i := range len(k.syms) / k.per {
		if !slices.ContainsFunc(k.row(i), func(s Keysym) bool { return s != 0 }) {
			out = append(out, k.min+byte(i)) // #nosec G115 -- até 255 teclas
		}
	}
	slices.Reverse(out)
	return out
}

func (x *Conn) setKey(code byte, per int, s Keysym) error {
	var b body
	b.u8(code, byte(per), 0, 0) // #nosec G115 -- veio de um byte
	for range per {
		b.u32(uint32(s))
	}
	return x.send(opChangeKeyMapping, 1, b)
}

func (x *Conn) tap(code byte, mods ...byte) error {
	var err error
	for _, m := range mods {
		err = errors.Join(err, x.fake(keyPress, m, image.Point{}))
	}
	err = errors.Join(err, x.fake(keyPress, code, image.Point{}), x.fake(keyRelease, code, image.Point{}))
	for _, m := range slices.Backward(mods) {
		err = errors.Join(err, x.fake(keyRelease, m, image.Point{}))
	}
	return err
}

// Keys digita sem depender do teclado da pessoa. As letras que ele não tem (um acento, num teclado americano) vão para teclas sem uso, que
// ficam com elas até o Restore: devolvida logo, a tecla chegaria vazia ao programa que ainda não a leu.
type Keys struct {
	x    *Conn
	lent []lent // da mais antiga para a mais nova
}

type lent struct {
	code byte
	per  int
	sym  Keysym
}

// Keys é o teclado desta conexão.
func (x *Conn) Keys() *Keys { return &Keys{x: x} }

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// read lê o teclado de agora, e esquece as emprestadas que já não estão com a letra: trocar a disposição (a pessoa, a área de trabalho, um teclado
// que se liga) refaz o mapa inteiro.
func (k *Keys) read() (keyboard, error) {
	kb, err := k.x.keyboard()
	if err == nil {
		k.lent = slices.DeleteFunc(k.lent, func(l lent) bool { return kb.row(int(l.code - kb.min))[0] != l.sym })
	}
	return kb, err
}

// own: a tecla é do teclado da pessoa, e não uma emprestada, que pode mudar de letra.
func (k *Keys) own(kb keyboard, s Keysym) (code byte, shift, ok bool) {
	code, shift, ok = kb.find(s)
	return code, shift, ok && kb.group == 0 && !slices.ContainsFunc(k.lent, func(l lent) bool { return l.code == code })
}

// borrow põe os símbolos em teclas sem uso, e devolve a de cada um.
func (k *Keys) borrow(kb keyboard, syms []Keysym) (map[Keysym]byte, error) {
	out := map[Keysym]byte{}
	slices.SortStableFunc(k.lent, func(a, b lent) int { // as que já estão com uma dessas letras passam a ser as mais novas
		return cmp.Compare(btoi(slices.Contains(syms, a.sym)), btoi(slices.Contains(syms, b.sym)))
	})
	for _, l := range k.lent {
		if slices.Contains(syms, l.sym) {
			out[l.sym] = l.code
		}
	}
	free := kb.free()
	changed := false
	for _, s := range syms {
		if _, ok := out[s]; ok {
			continue
		}
		var code byte
		if len(free) > 0 {
			code, free = free[0], free[1:]
		} else {
			i := slices.IndexFunc(k.lent, func(l lent) bool { return !slices.Contains(syms, l.sym) })
			if i < 0 {
				return nil, errors.New("o teclado desta sessão não tem uma tecla livre para essa letra")
			}
			code = k.lent[i].code
			k.lent = slices.Delete(k.lent, i, i+1)
		}
		if err := k.x.setKey(code, kb.per, s); err != nil {
			return nil, err
		}
		k.lent, changed = append(k.lent, lent{code, kb.per, s}), true
		out[s] = code
	}
	if !changed {
		return out, nil
	}
	if err := k.x.sync(); err != nil {
		return nil, err
	}
	time.Sleep(remapPause)
	return out, nil
}

// Restore devolve as teclas emprestadas.
func (k *Keys) Restore() error {
	if len(k.lent) == 0 {
		return nil
	}
	time.Sleep(remapPause)
	_, err := k.read() // a que já é do teclado novo não se apaga
	for _, l := range k.lent {
		err = errors.Join(err, k.x.setKey(l.code, l.per, 0))
	}
	k.lent = nil
	return errors.Join(err, k.x.sync())
}

// borrowMax: quantas letras diferentes vão a teclas sem uso de cada vez; todo teclado tem mais que isso livres.
const borrowMax = 6

// Type digita o texto onde estiver o cursor.
func (k *Keys) Type(text string) error {
	kb, err := k.read()
	if err != nil {
		return err
	}
	shift, _, _ := kb.find(KeyShift)
	if caps, _, ok := kb.find(KeyCapsLock); ok && kb.caps { // ligado, ele trocaria maiúscula por minúscula
		if err := k.x.tap(caps); err != nil {
			return err
		}
		defer func() { _ = k.x.tap(caps); _ = k.x.sync() }()
	}
	for rest := []rune(text); len(rest) > 0; {
		// Um trecho com até borrowMax letras que o teclado não tem.
		var need []Keysym
		n := 0
		for ; n < len(rest); n++ {
			s := KeysymOf(rest[n])
			if _, sh, ok := k.own(kb, s); ok && (!sh || shift != 0) || slices.Contains(need, s) {
				continue
			}
			if len(need) == borrowMax {
				break
			}
			need = append(need, s)
		}
		at, err := k.borrow(kb, need)
		if err != nil {
			return err
		}
		for _, r := range rest[:n] {
			s := KeysymOf(r)
			if code, ok := at[s]; ok {
				err = k.x.tap(code)
			} else if code, sh, _ := kb.find(s); sh {
				err = k.x.tap(code, shift)
			} else {
				err = k.x.tap(code)
			}
			if err != nil {
				return err
			}
			time.Sleep(keyPause)
		}
		if err := k.x.sync(); err != nil {
			return err
		}
		if rest = rest[n:]; len(rest) == 0 {
			break
		}
		if kb, err = k.read(); err != nil { // as teclas emprestadas mudaram
			return err
		}
		time.Sleep(remapPause) // o programa lê o que já foi digitado antes de a tecla mudar de novo
	}
	return nil
}

// Press aperta uma combinação: os modificadores e, por último, a tecla.
func (k *Keys) Press(syms ...Keysym) error {
	kb, err := k.read()
	if err != nil {
		return err
	}
	codes := make([]byte, len(syms))
	var need []Keysym
	for i, s := range syms {
		code, shift, ok := kb.find(s) // em qualquer disposição: um Ctrl emprestado não funcionaria, e a tecla da letra é a mesma
		if !ok || shift {
			need = append(need, s)
		}
		codes[i] = code
	}
	at, err := k.borrow(kb, need)
	if err != nil {
		return err
	}
	for i, s := range syms {
		if c, ok := at[s]; ok {
			codes[i] = c
		}
	}
	last := len(codes) - 1
	return errors.Join(k.x.tap(codes[last], codes[:last]...), k.x.sync())
}
