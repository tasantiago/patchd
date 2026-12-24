package mutter

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/x11"
)

type teclas = [][]x11.Keysym

// Um pedaço do teclado brasileiro: o til e o acento agudo são teclas à parte, e o acento grave sozinho pede o AltGr e o Shift.
var brasileiro = map[x11.Keysym]int{'a': 0, 'A': 1, 'e': 0, 'u': 0, 'o': 0, 'ç': 0, 'Ç': 1, '~': 2, '`': 3, 0xfe53: 0, 0xfe52: 1, 0xfe51: 0, 0xfe57: 1, 0x20ac: 2, 0xad2: 2}

func TestTeclasDeCadaLetra(t *testing.T) {
	const ctrl, shift, altgr = x11.KeyControl, x11.KeyShift, x11.KeyLevel3
	for _, c := range []struct {
		letra   rune
		teclado map[x11.Keysym]int
		quer    teclas
	}{
		{'a', brasileiro, teclas{{'a'}}},
		{'Ç', brasileiro, teclas{{shift, 'Ç'}}},
		{'~', brasileiro, teclas{{altgr, '~'}}},
		{'`', brasileiro, teclas{{altgr, shift, '`'}}},
		{'ã', brasileiro, teclas{{0xfe53}, {'a'}}},
		{'Â', brasileiro, teclas{{shift, 0xfe52}, {shift, 'A'}}},
		{'é', brasileiro, teclas{{0xfe51}, {'e'}}},
		{'ü', brasileiro, teclas{{shift, 0xfe57}, {'u'}}},
		{'€', brasileiro, teclas{{altgr, 0x20ac}}},
		{'“', brasileiro, teclas{{altgr, 0xad2}}},
		{'z', brasileiro, teclas{{'z'}}}, // sem saber a tecla, ainda assim ela
		{'Z', nil, teclas{{shift, 'Z'}}},
		{'à', brasileiro, teclas{{ctrl, shift, 'u'}, {'e'}, {'0'}, {' '}}},
		{'ẽ', brasileiro, teclas{{0xfe53}, {'e'}}},
		{'ő', brasileiro, teclas{{ctrl, shift, 'u'}, {'1'}, {'5'}, {'1'}, {' '}}},
		{'ã', nil, teclas{{ctrl, shift, 'u'}, {'e'}, {'3'}, {' '}}},
		{'😀', nil, teclas{{ctrl, shift, 'u'}, {'1'}, {'f'}, {'6'}, {'0'}, {'0'}, {' '}}},
		{'?', nil, teclas{{'?'}}},
	} {
		if l, pelo := strokes(c.letra, c.teclado); !reflect.DeepEqual(teclas(l), c.quer) || pelo != (len(l) > 2) {
			t.Errorf("%c: %x (pelo número: %v); quero %x", c.letra, l, pelo, c.quer)
		}
	}
}

func TestDisposicaoEmUso(t *testing.T) {
	for _, c := range []struct {
		usadas, todas string
		quer          int
	}{
		{"@a(ss) []\n", "@a(ss) []\n", 0},
		{"", "", 0},
		{"@a(ss) []\n", "[('xkb', 'us'), ('xkb', 'br')]\n", 0},
		{"[('xkb', 'br'), ('xkb', 'us')]\n", "[('xkb', 'us'), ('xkb', 'br')]\n", 1},
		{"[('xkb', 'us'), ('xkb', 'br')]\n", "[('xkb', 'us'), ('xkb', 'br')]\n", 0},
		{"[('xkb', 'us+intl'), ('xkb', 'br')]\n", "[('xkb', 'br'), ('ibus', 'mozc-jp'), ('xkb', 'us+intl')]\n", 2},
		{"[('xkb', 'fr')]\n", "[('xkb', 'us'), ('xkb', 'br')]\n", 0}, // já não está na lista
	} {
		if n := layoutInUse(func(k string) string { return map[string]string{"mru-sources": c.usadas, "sources": c.todas}[k] }); n != c.quer {
			t.Errorf("%q de %q: %d", c.usadas, c.todas, n)
		}
	}
}

// Com o Caps Lock ligado, ele é desligado antes do texto e volta depois.
func TestCapsLockDoGNOME(t *testing.T) {
	dir, antes := t.TempDir(), capsLights
	capsLights = filepath.Join(dir, "*::capslock", "brightness")
	t.Cleanup(func() { capsLights = antes })
	luz := func(nome, v string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, nome), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, nome, "brightness"), []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if capsLockOn() {
		t.Error("sem luz nenhuma")
	}
	if os.PathSeparator == '\\' {
		t.Skip("o Windows não aceita os dois-pontos no nome")
	}
	luz("input3::capslock", "0\n")
	luz("input3::numlock", "1\n")
	if capsLockOn() {
		t.Error("desligado")
	}
	luz("input9::capslock", "1\n")
	if !capsLockOn() {
		t.Error("ligado no segundo teclado")
	}
	g := novoGNOME(t)
	s := abre(t)
	s.layout = nil
	if err := s.Press(x11.KeyShift); err != nil { // o toque de graça
		t.Fatal(err)
	}
	g.tira()
	s.layout = func(context.Context) map[x11.Keysym]int { return brasileiro }
	if err := s.Type("A"); err != nil {
		t.Fatal(err)
	}
	if l := strings.Join(g.tira(), " "); l != "+ffe5 -ffe5 +ffe1 +41 -41 -ffe1 +ffe5 -ffe5" {
		t.Errorf("%s", l)
	}
}
