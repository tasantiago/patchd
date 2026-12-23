package ease

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

const gsettings = "/usr/bin/gsettings" // o GNOME; os outros ambientes guardam isto cada um de um jeito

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

var pages map[string]string // cada ambiente tem as suas

var xkbNames = map[string]string{"br": "Português (Brasil)", "us": "Inglês (Estados Unidos)", "us+intl": "Inglês (Estados Unidos, internacional)", "pt": "Português (Portugal)", "es": "Espanhol", "latam": "Espanhol (América Latina)"}

func read(ctx context.Context) State {
	return readFrom(ctx, "/sys/class/leds", os.Getenv("XDG_CURRENT_DESKTOP"))
}

func readFrom(ctx context.Context, leds, desktop string) (s State) {
	lit := func(name string) (on, known bool) {
		l, _ := filepath.Glob(filepath.Join(leds, "*::"+name, "brightness"))
		for _, f := range l {
			b, err := os.ReadFile(f) // #nosec G304 -- o /sys do núcleo
			known = known || err == nil
			on = on || strings.TrimSpace(string(b)) == "1"
		}
		return on, known
	}
	caps, known := lit("capslock")
	s.Caps, s.Read = caps, known
	if num, ok := lit("numlock"); ok {
		s.NumOff = !num
	}
	if !strings.Contains(strings.ToUpper(desktop), "GNOME") {
		return s
	}
	on := map[string]bool{}
	for _, schema := range []string{"org.gnome.desktop.a11y.keyboard", "org.gnome.desktop.peripherals.mouse", "org.gnome.desktop.a11y.applications", "org.gnome.desktop.a11y.interface", "org.gnome.desktop.input-sources"} {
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
			case "mru-sources", "sources": // a primeira da lista das usadas há pouco é a de agora
				for i, x := range parseSources(f[2]) {
					if i == 0 && (s.Layout == nil || f[1] == "mru-sources") {
						s.Layout = &x
					}
					s.Others = append(s.Others, x)
				}
			}
		}
	}
	for _, what := range Features {
		if slices.ContainsFunc(keys[what], func(k string) bool { return on[k] }) {
			s.On = append(s.On, what)
		}
		if keys[what] != nil {
			s.CanOff = append(s.CanOff, what)
		}
	}
	return s
}

// parseSources lê "[('xkb', 'br'), ('xkb', 'us+intl')]".
func parseSources(v string) (out []Layout) {
	f := strings.Split(v, "'")
	for i := 1; i+2 < len(f); i += 4 {
		if f[i] == "xkb" {
			id := f[i+2]
			base, _, _ := strings.Cut(id, "+")
			out = append(out, Layout{ID: id, Name: cmp.Or(xkbNames[id], xkbNames[base], id), Ours: base == "br"})
		}
	}
	return out
}

func off(ctx context.Context, what string) error {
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

func use(context.Context, string) error  { return ErrUnsupported }
func open(context.Context, string) error { return ErrUnsupported }
