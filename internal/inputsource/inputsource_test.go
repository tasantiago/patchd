package inputsource

import (
	"slices"
	"testing"
)

func TestFonteEmUso(t *testing.T) {
	for _, c := range []struct {
		lista, usadas string
		quer          int
	}{
		{"[('xkb', 'br')]", "[('xkb', 'us')]", 0},
		{"[('xkb', 'us'), ('xkb', 'br')]", "@a(ss) []", 0},
		{"[('xkb', 'us'), ('xkb', 'br')]", "[('xkb', 'br'), ('xkb', 'us')]", 1},
		{"[('xkb', 'us'), ('ibus', 'mozc-jp'), ('xkb', 'br')]", "[('xkb', 'br'), ('xkb', 'fr'), ('ibus', 'mozc-jp')]", 2},
		// Só uma das usadas ainda está na lista: o GNOME esquece a ordem. Conferido digitando no GNOME 46.
		{"[('xkb', 'us+intl'), ('xkb', 'br')]", "[('xkb', 'br'), ('xkb', 'us')]", 0},
		{"@a(ss) []", "[('xkb', 'br')]", -1},
		{"lixo", "", -1},
	} {
		if g := Current(Parse(c.lista), Parse(c.usadas)); g != c.quer {
			t.Errorf("%s, usadas %s: %d", c.lista, c.usadas, g)
		}
	}
}

func TestListaIdaEVolta(t *testing.T) {
	const texto = "[('xkb', 'us+intl'), ('ibus', 'mozc-jp')]"
	l := Parse(texto)
	if !slices.Equal(l, []Source{{"xkb", "us+intl"}, {"ibus", "mozc-jp"}}) || Format(l) != texto || Format(nil) != "[]" {
		t.Errorf("%q %q", l, Format(l))
	}
}
