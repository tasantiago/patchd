package ease

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/deskset"
	"github.com/tasantiago/patchd/internal/inputsource"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/x11"
)

// O GNOME guarda isto nas configurações dele, e no Wayland é quem manda no teclado. Nos outros ambientes, com X11, quem sabe é o servidor gráfico.
const (
	gsettings    = "/usr/bin/gsettings"
	inputSources = "org.gnome.desktop.input-sources"
)

var run platform.Runner = platform.ExecRunner{Timeout: 5 * time.Second}

// keys: onde o GNOME guarda cada recurso. Mais de uma chave: basta uma ligada, e desligar é nas duas.
var keys = map[string][]string{
	SlowKeys:  {"org.gnome.desktop.a11y.keyboard slowkeys-enable", "org.gnome.desktop.a11y.keyboard bouncekeys-enable"},
	Sticky:    {"org.gnome.desktop.a11y.keyboard stickykeys-enable"},
	MouseKeys: {"org.gnome.desktop.a11y.keyboard mousekeys-enable"},
	Swapped:   {"org.gnome.desktop.peripherals.mouse left-handed"},
	Magnifier: {"org.gnome.desktop.a11y.applications screen-magnifier-enabled"},
	Reader:    {"org.gnome.desktop.a11y.applications screen-reader-enabled"},
	Contrast:  {"org.gnome.desktop.a11y.interface high-contrast"},
}

// inX: os que se leem e se desligam no servidor X.
var inX = map[string]uint32{SlowKeys: x11.SlowKeys | x11.BounceKeys, Sticky: x11.StickyKeys, MouseKeys: x11.MouseKeys}

func pages() map[string]string {
	out := map[string]string{}
	for page, at := range map[string]string{PageKeyboard: deskset.Access, PageLanguage: deskset.Keyboard, PageMouse: deskset.Mouse, PageDisplay: deskset.Display, PageBar: deskset.Panel,
		Magnifier: deskset.Access, Reader: deskset.Access, Contrast: deskset.Access} {
		if deskset.Has(at) {
			out[page] = at
		}
	}
	return out
}

var xkbNames = map[string]string{"br": "Português (Brasil)", "us": "Inglês (Estados Unidos)", "us+intl": "Inglês (Estados Unidos, internacional)", "pt": "Português (Portugal)", "es": "Espanhol", "latam": "Espanhol (América Latina)", "gb": "Inglês (Reino Unido)"}

func isGnome() bool {
	return strings.Contains(strings.ToUpper(os.Getenv("XDG_CURRENT_DESKTOP")), "GNOME")
}

// session abre a conexão com o servidor X da sessão. No Wayland, o que ele diz do teclado não é o de verdade.
func session() (*x11.Conn, error) {
	if os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland" {
		return nil, ErrUnsupported
	}
	auth := os.Getenv("XAUTHORITY")
	if home, err := os.UserHomeDir(); auth == "" && err == nil {
		auth = filepath.Join(home, ".Xauthority")
	}
	return x11.Dial(os.Getenv("DISPLAY"), auth)
}

func read(ctx context.Context) (s State) {
	s = lights("/sys/class/leds")
	if isGnome() {
		readGnome(ctx, &s)
	} else if x, err := session(); err == nil {
		readX(x, &s)
		_ = x.Close()
	}
	return s
}

// lights: as luzes do teclado.
func lights(leds string) (s State) {
	lit := func(name string) (on, known bool) {
		l, _ := filepath.Glob(filepath.Join(leds, "*::"+name, "brightness"))
		for _, f := range l {
			b, err := os.ReadFile(f) // #nosec G304 -- o /sys do núcleo
			known = known || err == nil
			on = on || strings.TrimSpace(string(b)) == "1"
		}
		return on, known
	}
	s.Caps, s.Read = lit("capslock")
	if num, ok := lit("numlock"); ok {
		s.NumOff = !num
	}
	return s
}

func layoutOf(id string) Layout {
	base, _, _ := strings.Cut(id, "+")
	return Layout{ID: id, Name: cmp.Or(xkbNames[id], xkbNames[base], id), Ours: base == "br"}
}

func readX(x *x11.Conn, s *State) {
	k, err := x.KeyboardState()
	if err != nil {
		return
	}
	s.Read, s.Caps = true, s.Caps || k.Caps
	for _, what := range Features {
		if bits, ok := inX[what]; ok {
			if s.CanOff = append(s.CanOff, what); k.On&bits != 0 {
				s.On = append(s.On, what)
			}
		}
	}
	for i, id := range k.Layouts {
		l := layoutOf(id)
		if i == k.Now {
			s.Layout = &l
		}
		s.Others = append(s.Others, l)
	}
	s.CanUse = len(s.Others) > 1
}

func readGnome(ctx context.Context, s *State) {
	on := map[string]bool{}
	var sources, used []inputsource.Source
	for _, schema := range []string{"org.gnome.desktop.a11y.keyboard", "org.gnome.desktop.peripherals.mouse", "org.gnome.desktop.a11y.applications", "org.gnome.desktop.a11y.interface", inputSources} {
		out, err := run.Run(ctx, gsettings, "list-recursively", schema)
		if err != nil {
			continue
		}
		s.Read = true
		for l := range strings.Lines(string(out)) {
			f := strings.SplitN(strings.TrimSpace(l), " ", 3)
			if len(f) < 3 {
				continue
			}
			switch on[f[0]+" "+f[1]] = f[2] == "true"; f[1] {
			case "sources":
				sources = inputsource.Parse(f[2])
			case "mru-sources":
				used = inputsource.Parse(f[2])
			}
		}
	}
	now := inputsource.Current(sources, used)
	for i, x := range sources {
		if x.Kind != "xkb" {
			continue
		}
		l := layoutOf(x.ID)
		if i == now {
			s.Layout = &l
		}
		s.Others = append(s.Others, l)
	}
	s.CanUse = len(s.Others) > 1
	for _, what := range Features {
		if slices.ContainsFunc(keys[what], func(k string) bool { return on[k] }) {
			s.On = append(s.On, what)
		}
		if keys[what] != nil {
			s.CanOff = append(s.CanOff, what)
		}
	}
}

func off(ctx context.Context, what string) error {
	if !isGnome() {
		x, err := session()
		if err != nil || inX[what] == 0 {
			return ErrUnsupported
		}
		defer func() { _ = x.Close() }()
		return x.TurnOff(inX[what])
	}
	if keys[what] == nil {
		return ErrUnsupported
	}
	for _, k := range keys[what] {
		schema, key, _ := strings.Cut(k, " ")
		if _, err := run.Run(ctx, gsettings, "set", schema, key, "false"); err != nil {
			return err
		}
	}
	return nil
}

func use(ctx context.Context, id string) error {
	if isGnome() {
		return useGnome(ctx, id)
	}
	x, err := session()
	if err != nil {
		return ErrUnsupported
	}
	defer func() { _ = x.Close() }()
	k, err := x.KeyboardState()
	if err != nil {
		return err
	}
	i := slices.Index(k.Layouts, id)
	if i < 0 {
		return ErrUnknown
	}
	return x.UseLayout(i)
}

// usePause: o tempo de o ambiente gráfico ver a lista mudar.
var usePause = 800 * time.Millisecond

// useGnome: o GNOME não tem um comando para trocar de fonte de entrada. Com uma só na lista, ele passa a ela; devolvidas as outras, continua
// nela, que fica sendo a primeira. A lista das usadas vai junto, para ele começar por esta também no próximo login.
func useGnome(ctx context.Context, id string) error {
	out, err := run.Run(ctx, gsettings, "get", inputSources, "sources")
	if err != nil {
		return err
	}
	all, one := inputsource.Parse(string(out)), inputsource.Source{Kind: "xkb", ID: id}
	i := slices.Index(all, one)
	if i < 0 {
		return ErrUnknown
	}
	ctx = context.WithoutCancel(ctx) // a lista da pessoa volta inteira, aconteça o que acontecer
	set := func(key string, l ...inputsource.Source) error {
		_, err := run.Run(ctx, gsettings, "set", inputSources, key, inputsource.Format(l))
		return err
	}
	err = set("sources", one)
	time.Sleep(usePause)
	all = append([]inputsource.Source{one}, slices.Delete(all, i, i+1)...)
	return errors.Join(err, set("sources", all...), set("mru-sources", all...))
}

func open(_ context.Context, page string) error { return deskset.Open(page) }
