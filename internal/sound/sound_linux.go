package sound

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
)

// O PulseAudio e o PipeWire respondem ao pactl; o PipeWire, sozinho, ao wpctl.
const (
	pactl = "/usr/bin/pactl"
	wpctl = "/usr/bin/wpctl"
)

var settings map[string]string // cada ambiente tem as suas

var run platform.Runner = platform.ExecRunner{Timeout: readLimit}

func read(ctx context.Context) (s State) {
	side := func(kind, def, alias string) (*Device, []string, bool) {
		if out, err := run.Run(ctx, pactl, def); err == nil {
			if list, err := run.Run(ctx, pactl, "list", kind); err == nil {
				d, others := parsePactl(string(list), string(out))
				return d, others, true
			}
		}
		if out, err := run.Run(ctx, wpctl, "get-volume", alias); err == nil {
			d := parseWpctl(string(out))
			return d, nil, d != nil
		}
		return nil, nil, false
	}
	s.Out, s.Others, s.OutRead = side("sinks", "get-default-sink", "@DEFAULT_AUDIO_SINK@")
	s.Mic, _, s.MicRead = side("sources", "get-default-source", "@DEFAULT_AUDIO_SOURCE@")
	s.Cameras, s.CamRead = camerasIn("/sys/class/video4linux")
	return s
}

// camerasIn: cada câmera aparece mais de uma vez (a imagem e os dados dela), com o mesmo nome.
func camerasIn(dir string) (out []Camera, ok bool) {
	list, err := os.ReadDir(dir)
	if err != nil {
		return nil, os.IsNotExist(err) // sem o driver de vídeo carregado, não há câmera
	}
	for _, e := range list {
		b, _ := os.ReadFile(filepath.Join(dir, filepath.Base(e.Name()), "name")) // #nosec G304 -- do próprio /sys
		c := Camera{Name: cmp.Or(strings.TrimSpace(string(b)), e.Name())}
		if len(out) < maxListed && !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, true
}

func unmute(ctx context.Context, side string) error {
	kind, alias, pipe := "sink", "@DEFAULT_SINK@", "@DEFAULT_AUDIO_SINK@"
	if side == Mic {
		kind, alias, pipe = "source", "@DEFAULT_SOURCE@", "@DEFAULT_AUDIO_SOURCE@"
	}
	if _, err := run.Run(ctx, pactl, "set-"+kind+"-mute", alias, "0"); err == nil {
		if out, err := run.Run(ctx, pactl, "get-"+kind+"-volume", alias); err == nil && parseVolume(string(out)) >= Audible {
			return nil
		}
		_, err = run.Run(ctx, pactl, "set-"+kind+"-volume", alias, "50%")
		return err
	}
	if _, err := run.Run(ctx, wpctl, "set-mute", pipe, "0"); err != nil {
		return err
	}
	if out, err := run.Run(ctx, wpctl, "get-volume", pipe); err == nil {
		if d := parseWpctl(string(out)); d != nil && d.Volume >= Audible {
			return nil
		}
	}
	_, err := run.Run(ctx, wpctl, "set-volume", pipe, "0.5")
	return err
}

func open(context.Context, string) error { return ErrUnsupported }
