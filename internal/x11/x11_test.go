package x11

import (
	"encoding/binary"
	"image"
	"image/color"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Sem servidor nenhum: o que se lê de arquivos e de respostas, inteiro, cortado e de outros formatos.

func TestTelaQueSeAbre(t *testing.T) {
	for d, quer := range map[string]string{":0": "0", ":10.0": "10", ":1": "1", "": "", "0": "", ":": "", ":x": "", "maquina:0": "", ":0/../x": "", ":-1": "", ":99999999": ""} {
		if n, err := displayNumber(d); n != quer || (err == nil) != (quer != "") {
			t.Errorf("%q: %q %v", d, n, err)
		}
	}
	if _, err := Dial("maquina:0", ""); err == nil || !strings.Contains(err.Error(), "inválida") {
		t.Errorf("tela de outro computador: %v", err)
	}
}

func TestCookies(t *testing.T) {
	campo := func(s string) string { return string([]byte{byte(len(s) >> 8), byte(len(s))}) + s }
	item := func(numero, tipo, cookie string) string {
		return "\x01\x00" + campo("note") + campo(numero) + campo(tipo) + campo(cookie)
	}
	tudo := item("1", cookieName, "da-um") + item("0", "OUTRO", "x") + item("0", cookieName, "da-zero") + item("", cookieName, "de-todas")
	arq := filepath.Join(t.TempDir(), "auth")
	for n := range len(tudo) + 1 { // cortado em qualquer lugar, não quebra
		if err := os.WriteFile(arq, []byte(tudo[:n]), 0o600); err != nil {
			t.Fatal(err)
		}
		l := cookies(arq, "0")
		if n == len(tudo) && (len(l) != 2 || string(l[0]) != "da-zero" || string(l[1]) != "de-todas") {
			t.Errorf("%q", l)
		}
		for _, c := range l {
			if string(c) == "da-um" || string(c) == "x" {
				t.Errorf("cortado em %d: %q", n, l)
			}
		}
	}
	if cookies(filepath.Join(t.TempDir(), "nao-existe"), "0") != nil {
		t.Error("sem o arquivo")
	}
}

func apresentacao(prof, bpp byte, r, g, b uint32) []byte {
	var p body
	p.u32(0, 0x200000, 0x1fffff, 0)
	p.u16(3, 65535)
	p.u8(1, 1, 0, 0, 32, 32, 8, 255)
	p.u32(0)
	p.pad([]byte("abc"))
	p.u8(prof, bpp, 32, 0, 0, 0, 0, 0)
	p.u32(0x50, 0x20, 0xffffff, 0, 0)
	p.u16(1280, 720, 0, 0, 1, 1)
	p.u32(0x21)
	p.u8(0, 0, prof, 1)
	p.u8(prof, 0)
	p.u16(1)
	p.u32(0)
	p.u32(0x21, 0, r, g, b, 0)
	return p
}

func TestApresentacaoDoServidor(t *testing.T) {
	p := apresentacao(24, 32, 0xff0000, 0xff00, 0xff)
	s, err := parseSetup(p)
	if err != nil || s.root != 0x50 || s.idBase != 0x200000 || s.rootW != 1280 || s.bpp != 32 || s.scanPad != 32 || s.red != 0xff0000 || s.minKey != 8 || s.maxKey != 255 {
		t.Fatalf("%+v %v", s, err)
	}
	for n := range len(p) {
		if _, err := parseSetup(p[:n]); err == nil {
			t.Errorf("cortada em %d, foi aceita", n)
		}
	}
	if _, err := parseSetup(apresentacao(8, 8, 0, 0, 0)); err == nil || !strings.Contains(err.Error(), "formato de cor") {
		t.Errorf("tela de 256 cores: %v", err)
	}
}

func TestFormatosDeCor(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	cores := []color.RGBA{{255, 0, 0, 255}, {0, 255, 0, 255}, {0, 0, 255, 255}, {255, 255, 255, 255}, {0, 0, 0, 255}, {255, 255, 0, 255}}
	for i, c := range cores {
		img.SetRGBA(i%3, i/3, c)
	}
	for nome, s := range map[string]setup{
		"24 bits em 4 bytes":          {bpp: 32, scanPad: 32, red: 0xff0000, green: 0xff00, blue: 0xff},
		"30 bits":                     {bpp: 32, scanPad: 32, red: 0x3ff00000, green: 0xffc00, blue: 0x3ff},
		"16 bits, com sobra na linha": {bpp: 16, scanPad: 32, red: 0xf800, green: 0x7e0, blue: 0x1f},
		"3 bytes":                     {bpp: 24, scanPad: 32, red: 0xff, green: 0xff00, blue: 0xff0000},
		"o byte maior primeiro":       {bpp: 32, scanPad: 32, msbImage: true, red: 0xff0000, green: 0xff00, blue: 0xff},
	} {
		p := s.fromRGBA(img)
		volta, err := s.toRGBA(p, 3, 2)
		if err != nil {
			t.Errorf("%s: %v", nome, err)
			continue
		}
		for i, c := range cores {
			if got := volta.RGBAAt(i%3, i/3); got != c {
				t.Errorf("%s: o ponto %d é %v; quero %v", nome, i, got, c)
			}
		}
		if _, err := s.toRGBA(p[:len(p)-1], 3, 2); err == nil {
			t.Errorf("%s: cópia cortada aceita", nome)
		}
	}
}

func TestLetrasDoTeclado(t *testing.T) {
	for r, quer := range map[rune]Keysym{'a': 'a', '~': '~', 'ç': 0xe7, '\u00a0': 0xa0, '€': 0x010020ac, '日': 0x010065e5, '\u0085': 0x01000085} {
		if KeysymOf(r) != quer {
			t.Errorf("%q: %x", r, KeysymOf(r))
		}
	}
	k := keyboard{min: 10, per: 4, syms: []Keysym{'a', 0, 0, 0, '1', '!', 0, 0, 0, 0, 0, 0, KeyShift, 0, 0, 0, 0, 0, 0, 0}}
	for s, quer := range map[Keysym]struct {
		code      byte
		shift, ok bool
	}{'a': {10, false, true}, 'A': {10, true, true}, '!': {11, true, true}, KeyShift: {13, false, true}, 'z': {}, 0xc1: {}} {
		if c, sh, ok := k.find(s); c != quer.code || sh != quer.shift || ok != quer.ok {
			t.Errorf("%x: %d %v %v", s, c, sh, ok)
		}
	}
	if l := k.free(); len(l) != 2 || l[0] != 14 || l[1] != 12 {
		t.Errorf("livres: %v", l)
	}
}

func TestNumerosDoPedido(t *testing.T) {
	var b body
	b.i16(-1, 40000, -40000)
	b.pad([]byte("abc"))
	if len(b)%4 != 0 || int16(binary.LittleEndian.Uint16(b)) != -1 || int16(binary.LittleEndian.Uint16(b[2:])) != 32767 || int16(binary.LittleEndian.Uint16(b[4:])) != -32768 {
		t.Errorf("% x", b)
	}
	if (&Conn{}).send(1, 0, make(body, maxBody+4)) == nil {
		t.Error("um pedido maior que o protocolo aceita")
	}
}

// tecla monta uma do XkbGetMap: as disposições dela, cada uma com os símbolos na ordem dos níveis.
func tecla(disposicoes ...[]Keysym) []byte {
	largura := 0
	for _, d := range disposicoes {
		largura = max(largura, len(d))
	}
	var b body
	b.u8(0, 0, 0, 0, byte(len(disposicoes)), byte(largura))
	b.u16(uint16(len(disposicoes) * largura))
	for _, d := range disposicoes {
		for i := range largura {
			s := Keysym(0)
			if i < len(d) {
				s = d[i]
			}
			b.u32(uint32(s))
		}
	}
	return b
}

func TestDisposicoesDoTeclado(t *testing.T) {
	p := make([]byte, 40)
	p[20] = 6
	p = append(p, tecla()...)                                                       // sem nada
	p = append(p, tecla([]Keysym{KeyReturn})...)                                    // a mesma em todas
	p = append(p, tecla([]Keysym{'[', '{'}, []Keysym{0xfe51, 0xfe50, '´', '`'})...) // us e br
	p = append(p, tecla([]Keysym{'a', 'A'}, []Keysym{'a', 'A'}, []Keysym{'ф', 'Ф'}, []Keysym{'q', 'A'})...)
	p = append(p, tecla([]Keysym{'7', '&', '}'})...)
	p = append(p, tecla([]Keysym{']', '}'})...)
	for grupo, quer := range []map[Keysym]int{
		{KeyReturn: 0, '[': 0, '{': 1, 'a': 0, 'A': 1, '7': 0, '&': 1, '}': 2, ']': 0},
		{KeyReturn: 0, 0xfe51: 0, 0xfe50: 1, '´': 2, '`': 3, 'a': 0, 'A': 1, '7': 0, '&': 1, '}': 2, ']': 0},
		{KeyReturn: 0, '[': 0, '{': 1, 'ф': 0, 'Ф': 1, '7': 0, '&': 1, '}': 2, ']': 0},
		{KeyReturn: 0, 0xfe51: 0, 0xfe50: 1, '´': 2, '`': 3, 'q': 0, 'A': 1, '7': 0, '&': 1, '}': 2, ']': 0},
	} {
		if m, err := parseLayout(p, grupo); err != nil || !maps.Equal(m, quer) {
			t.Errorf("%d: %v %v", grupo, m, err)
		}
	}
	for n := range len(p) {
		if _, err := parseLayout(p[:n], 0); err == nil {
			t.Errorf("cortado em %d, foi aceito", n)
		}
	}
}
