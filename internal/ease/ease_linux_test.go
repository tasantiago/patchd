package ease

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/inputsource"
	"github.com/tasantiago/patchd/internal/x11/x11test"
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
	t.Setenv("XDG_CURRENT_DESKTOP", "ubuntu:GNOME")
	fontes := func(lista, usadas string) string {
		return "org.gnome.desktop.input-sources sources " + lista + "\norg.gnome.desktop.input-sources mru-sources " + usadas + "\n"
	}
	g := comGnome(t, map[string]string{
		"list-recursively org.gnome.desktop.a11y.keyboard":          "org.gnome.desktop.a11y.keyboard bouncekeys-enable true\norg.gnome.desktop.a11y.keyboard slowkeys-enable false\norg.gnome.desktop.a11y.keyboard stickykeys-enable true\norg.gnome.desktop.a11y.keyboard mousekeys-accel-time 1200\n",
		"list-recursively org.gnome.desktop.a11y.applications":      "org.gnome.desktop.a11y.applications screen-magnifier-enabled true\n",
		"set org.gnome.desktop.a11y.keyboard slowkeys-enable false": "", "set org.gnome.desktop.a11y.keyboard bouncekeys-enable false": "",
	})
	for nome, c := range map[string]struct {
		texto, agora, melhor string
		outros               int
	}{
		"a usada há pouco": {fontes("[('xkb', 'br'), ('xkb', 'us+intl'), ('ibus', 'x')]", "[('xkb', 'us+intl'), ('xkb', 'br')]"), "Inglês (Estados Unidos, internacional)", "br", 1},
		// A lista das usadas guarda a que a pessoa já tirou: ela não é a de agora.
		"a usada que saiu da lista": {fontes("[('xkb', 'us+intl')]", "[('xkb', 'br'), ('xkb', 'us+intl')]"), "Inglês (Estados Unidos, internacional)", "", 0},
		"nunca trocou":              {fontes("[('xkb', 'br'), ('xkb', 'us')]", "@a(ss) []"), "Português (Brasil)", "us", 1},
		"nenhuma escolhida":         {fontes("@a(ss) []", "@a(ss) []"), "", "", 0},
	} {
		g.saidas["list-recursively org.gnome.desktop.input-sources"] = c.texto
		s := Read(t.Context())
		if l := s.Layout; (l == nil) != (c.agora == "") || l != nil && l.Name != c.agora || len(s.Others) != c.outros {
			t.Errorf("%s: %+v %+v", nome, s, s.Layout)
		}
		if b, ok := s.Best(); b.ID != c.melhor || ok != (c.melhor != "") {
			t.Errorf("%s: a oferecida: %+v %v", nome, b, ok)
		}
		if !s.Read || !slices.Equal(s.On, []string{SlowKeys, Sticky, Magnifier}) || !slices.Contains(s.CanOff, Reader) || slices.Contains(s.CanOff, Gray) {
			t.Errorf("%s: %+v", nome, s)
		}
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
}

func TestLuzesDoTeclado(t *testing.T) {
	if s := lights(luzes(t, map[string]string{"input3::capslock": "1", "input3::numlock": "0", "input9::capslock": "0"})); !s.Read || !s.Caps || !s.NumOff {
		t.Errorf("%+v", s)
	}
	if s := lights(luzes(t, map[string]string{"input3::numlock": "1"})); s.Read || s.NumOff {
		t.Errorf("%+v", s)
	}
}

// ambiente faz o papel do GNOME: com uma fonte só, passa a ela; com mais, fica na de agora, se ela continua na lista.
type ambiente struct {
	valores map[string]string
	agora   string
	listas  []string
	falha   string // o valor que ele não aceita
}

func (a *ambiente) Run(_ context.Context, _ string, args ...string) ([]byte, error) {
	switch {
	case args[0] == "get":
		return []byte(a.valores[args[2]] + "\n"), nil
	case args[0] == "set" && args[3] != a.falha:
		a.valores[args[2]] = args[3]
		if args[2] == "sources" {
			a.listas = append(a.listas, args[3])
			if l := inputsource.Parse(args[3]); !slices.ContainsFunc(l, func(s inputsource.Source) bool { return s.ID == a.agora }) {
				a.agora = l[0].ID
			}
		}
		return nil, nil
	}
	return nil, errors.New("não aceita")
}

func TestTrocaOArranjoNoGnome(t *testing.T) {
	t.Setenv("XDG_CURRENT_DESKTOP", "GNOME")
	antes, pausa := run, usePause
	usePause = time.Millisecond
	t.Cleanup(func() { run, usePause = antes, pausa })
	const lista, nova = "[('xkb', 'us+intl'), ('ibus', 'mozc-jp'), ('xkb', 'br')]", "[('xkb', 'br'), ('xkb', 'us+intl'), ('ibus', 'mozc-jp')]"
	novo := func(falha string) *ambiente {
		a := &ambiente{valores: map[string]string{"sources": lista, "mru-sources": "[('xkb', 'us+intl')]"}, agora: "us+intl", falha: falha}
		run = a
		return a
	}
	a := novo("")
	if err := use(t.Context(), "br"); err != nil || a.agora != "br" || !slices.Equal(a.listas, []string{"[('xkb', 'br')]", nova}) || a.valores["mru-sources"] != nova {
		t.Errorf("%v %+v", err, a)
	}
	a = novo("")
	if err := use(t.Context(), "fr"); !errors.Is(err, ErrUnknown) || len(a.listas) != 0 {
		t.Errorf("a que não está na lista: %v %+v", err, a)
	}
	a = novo("[('xkb', 'br')]")
	if err := use(t.Context(), "br"); err == nil || a.valores["sources"] != nova {
		t.Errorf("a lista volta inteira, e a pessoa fica sabendo: %v %+v", err, a)
	}
	// A janela da Central fechada no meio: a lista da pessoa não fica com uma só.
	a = novo("")
	ctx, fecha := context.WithCancel(t.Context())
	fecha()
	if err := use(ctx, "br"); err != nil || a.valores["sources"] != nova {
		t.Errorf("%v %+v", err, a)
	}
}

// As áreas de trabalho com X11: o servidor gráfico responde, e a troca é de verdade.
func TestTecladoNoX11(t *testing.T) {
	display, auth := x11test.Start(t, "640x480x24")
	bin, err := exec.LookPath("setxkbmap")
	if err != nil {
		t.Skip("sem o setxkbmap")
	}
	for k, v := range map[string]string{"DISPLAY": display, "XAUTHORITY": auth, "XDG_CURRENT_DESKTOP": "X-Cinnamon", "WAYLAND_DISPLAY": "", "XDG_SESSION_TYPE": "x11"} {
		t.Setenv(k, v)
	}
	if out, err := exec.Command(bin, "-layout", "us,br").CombinedOutput(); err != nil { // #nosec G204 -- só nos testes
		t.Skipf("o setxkbmap não rodou: %v %s", err, out)
	}
	s := Read(t.Context())
	if b, ok := s.Best(); !s.Read || s.Layout == nil || s.Layout.ID != "us" || !ok || b.ID != "br" || !slices.Equal(s.CanOff, []string{SlowKeys, Sticky, MouseKeys}) || len(s.On) != 0 {
		t.Fatalf("%+v %+v", s, s.Layout)
	}
	if err := Use(t.Context(), "br"); err != nil {
		t.Fatal(err)
	}
	if s := Read(t.Context()); s.Layout == nil || !s.Layout.Ours {
		t.Errorf("trocado: %+v", s.Layout)
	}
	if err := Use(t.Context(), "fr"); !errors.Is(err, ErrUnknown) {
		t.Errorf("a que não está na lista: %v", err)
	}
	if err := errors.Join(Off(t.Context(), Sticky), Off(t.Context(), SlowKeys)); err != nil {
		t.Error(err)
	}
	if err := Off(t.Context(), Magnifier); !errors.Is(err, ErrUnsupported) {
		t.Errorf("a lupa é do ambiente: %v", err)
	}
	// No Wayland, o servidor X fala de um teclado que não é o da pessoa.
	t.Setenv("WAYLAND_DISPLAY", "wayland-0")
	if s := Read(t.Context()); s.Layout != nil || len(s.CanOff) != 0 {
		t.Errorf("%+v", s)
	}
}
