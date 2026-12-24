package x11

import (
	"os"
	"os/exec"
	"slices"
	"testing"
)

func TestRegrasDoTeclado(t *testing.T) {
	for texto, quer := range map[string][]string{
		"evdev\x00abnt2\x00br,us\x00,intl\x00grp:alt_shift_toggle\x00": {"br", "us+intl"},
		"evdev\x00pc105\x00us\x00\x00\x00":                             {"us"},
		"evdev\x00pc105\x00br,us,es,pt,fr\x00\x00":                     {"br", "us", "es", "pt"},
		"evdev\x00pc105\x00\x00\x00":                                   nil,
		"evdev":                                                        nil,
		"":                                                             nil,
	} {
		if g := parseRules(texto); !slices.Equal(g, quer) {
			t.Errorf("%q: %q", texto, g)
		}
	}
}

func TestEstadoDoTecladoDeVerdade(t *testing.T) {
	s := abreServidor(t, "640x480x24")
	x := s.abre(t)
	bin, err := exec.LookPath("setxkbmap")
	if err != nil {
		t.Skip("sem o setxkbmap")
	}
	cmd := exec.Command(bin, "-model", "abnt2", "-layout", "br,us", "-variant", ",intl") // #nosec G204 -- só nos testes
	cmd.Env = append(os.Environ(), "DISPLAY="+s.display, "XAUTHORITY="+s.auth)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("o setxkbmap não rodou: %v %s", err, out)
	}
	estado := func() Keyboard {
		t.Helper()
		k, err := x.KeyboardState()
		if err != nil {
			t.Fatal(err)
		}
		return k
	}
	if k := estado(); !slices.Equal(k.Layouts, []string{"br", "us+intl"}) || k.Now != 0 || k.Caps || k.On != 0 {
		t.Errorf("no começo: %+v", k)
	}
	if err := x.UseLayout(1); err != nil {
		t.Fatal(err)
	}
	if k := estado(); k.Now != 1 {
		t.Errorf("trocada: %+v", k)
	}
	// O que cinco toques no Shift, ou segurá-lo, fariam.
	op, err := x.xkb()
	if err != nil {
		t.Fatal(err)
	}
	var b body
	b.u16(everyKeyboard)
	b.u8(make([]byte, 18)...)
	b.u32(SlowKeys|StickyKeys|MouseKeys, SlowKeys|StickyKeys|MouseKeys, 0)
	b.u8(make([]byte, 64)...)
	if err := x.send(op, 7, b); err != nil {
		t.Fatal(err)
	}
	if k := estado(); k.On != SlowKeys|StickyKeys|MouseKeys {
		t.Errorf("ligados: %+v", k)
	}
	if err := x.TurnOff(SlowKeys | BounceKeys); err != nil {
		t.Fatal(err)
	}
	if k := estado(); k.On != StickyKeys|MouseKeys || k.Now != 1 {
		t.Errorf("sobram os outros dois, e o arranjo não muda: %+v", k)
	}
	if err := x.UseLayout(0); err != nil {
		t.Fatal(err)
	}
	if k := estado(); k.Now != 0 {
		t.Errorf("de volta: %+v", k)
	}
}
