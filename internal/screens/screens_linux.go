package screens

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

const drm = "/sys/class/drm"

// Read lê o que o núcleo diz de cada saída de vídeo. Se as telas repetem ou estendem, só o ambiente gráfico sabe.
func Read(context.Context) (State, error) { return readDRM(drm) }

func readDRM(dir string) (s State, err error) {
	l, err := filepath.Glob(filepath.Join(dir, "card*-*"))
	if err != nil || len(l) == 0 {
		return s, ErrUnknown
	}
	read := func(path, file string) string {
		b, _ := os.ReadFile(filepath.Join(path, file)) // #nosec G304 -- o /sys do núcleo
		return strings.TrimSpace(string(b))
	}
	for _, c := range l {
		if read(c, "status") != "connected" {
			continue
		}
		x := Screen{Active: read(c, "enabled") == "enabled"}
		x.Plug, x.Own = plugOf(filepath.Base(c))
		if b, err := os.ReadFile(filepath.Join(c, "edid")); err == nil { // #nosec G304 -- idem
			x.Name = edidName(b)
		}
		s.Screens = append(s.Screens, x)
	}
	s.Screens = tidy(s.Screens)
	return s, nil
}

// Set não troca o modo aqui.
func Set(context.Context, string) error { return ErrUnknown }

func upright(string) error { return ErrUnknown }
