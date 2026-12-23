package ease

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type gnome struct {
	saidas map[string]string
	pediu  []string
}

func (g *gnome) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	l := strings.Join(args, " ")
	g.pediu = append(g.pediu, l)
	if out, ok := g.saidas[l]; ok && name == gsettings {
		return []byte(out), nil
	}
	return nil, errors.New("não existe")
}

func comGnome(t *testing.T, saidas map[string]string) *gnome {
	g, antes := &gnome{saidas: saidas}, run
	run = g
	t.Cleanup(func() { run = antes })
	return g
}

func luzes(t *testing.T, acesas map[string]string) string {
	dir := t.TempDir()
	for nome, v := range acesas {
		if err := os.MkdirAll(filepath.Join(dir, nome), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, nome, "brightness"), []byte(v+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestLeOGnome(t *testing.T) {
	g := comGnome(t, map[string]string{
		"list-recursively org.gnome.desktop.a11y.keyboard":          "org.gnome.desktop.a11y.keyboard bouncekeys-enable true\norg.gnome.desktop.a11y.keyboard slowkeys-enable false\norg.gnome.desktop.a11y.keyboard stickykeys-enable true\norg.gnome.desktop.a11y.keyboard mousekeys-accel-time 1200\n",
		"list-recursively org.gnome.desktop.a11y.applications":      "org.gnome.desktop.a11y.applications screen-magnifier-enabled true\n",
		"list-recursively org.gnome.desktop.input-sources":          "org.gnome.desktop.input-sources sources [('xkb', 'br'), ('xkb', 'us+intl'), ('ibus', 'x')]\norg.gnome.desktop.input-sources mru-sources [('xkb', 'us+intl'), ('xkb', 'br')]\n",
		"set org.gnome.desktop.a11y.keyboard slowkeys-enable false": "", "set org.gnome.desktop.a11y.keyboard bouncekeys-enable false": "",
	})
	s := readFrom(t.Context(), luzes(t, map[string]string{"input3::capslock": "1", "input3::numlock": "0", "input9::capslock": "0"}), "ubuntu:GNOME")
	if !s.Read || !s.Caps || !s.NumOff || !slices.Equal(s.On, []string{SlowKeys, Sticky, Magnifier}) || s.Layout == nil || s.Layout.Name != "Inglês (Estados Unidos, internacional)" || s.Layout.Ours || len(s.Others) != 4 || !s.Others[0].Ours || s.CanUse {
		t.Errorf("%+v %+v", s, s.Layout)
	}
	g.pediu = nil
	if err := Off(t.Context(), SlowKeys); err != nil || !slices.Equal(g.pediu, []string{"set org.gnome.desktop.a11y.keyboard slowkeys-enable false", "set org.gnome.desktop.a11y.keyboard bouncekeys-enable false"}) {
		t.Errorf("desliga as duas: %v %v", err, g.pediu)
	}
	if err := Off(t.Context(), Gray); !errors.Is(err, ErrUnsupported) {
		t.Errorf("o filtro de cores o GNOME não tem: %v", err)
	}
	if err := Off(t.Context(), Sticky); err == nil {
		t.Error("a falha do comando aparece")
	}
	// Outro ambiente gráfico: só o que o núcleo diz, e nenhum comando do GNOME.
	g.pediu = nil
	if s := readFrom(t.Context(), luzes(t, map[string]string{"input3::numlock": "1"}), "KDE"); s.Read || s.NumOff || len(s.On)+len(s.CanOff)+len(g.pediu) != 0 {
		t.Errorf("%+v %v", s, g.pediu)
	}
}
