package sound

import (
	"cmp"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/deskset"
	"github.com/tasantiago/patchd/internal/platform"
)

// O PulseAudio e o PipeWire respondem ao pactl; o PipeWire, sozinho, ao wpctl.
const (
	pactl = "/usr/bin/pactl"
	wpctl = "/usr/bin/wpctl"
)

var settings = map[string]string{Out: deskset.Sound, Mic: deskset.Sound}

var run platform.Runner = platform.ExecRunner{Timeout: readLimit}

func read(ctx context.Context) (s State) {
	if _, err := run.Run(ctx, pactl, "get-default-sink"); err == nil {
		s.Out, s.Others, s.OutRead = pulseSide(ctx, "sink")
		s.Mic, _, s.MicRead = pulseSide(ctx, "source")
	} else if out, err := run.Run(ctx, wpctl, "status"); err == nil { // o PipeWire responde: o que ele não acha, não há
		s.Out, s.Mic, s.OutRead, s.MicRead = pipeSide(ctx, Out), pipeSide(ctx, Mic), true, true
		s.Others = otherSinks(string(out))
	}
	s.Cameras, s.CamRead = camerasIn("/sys/class/video4linux")
	s.Settings = deskset.Has(deskset.Sound)
	return s
}

func pulseSide(ctx context.Context, kind string) (*Device, []string, bool) {
	def, err := run.Run(ctx, pactl, "get-default-"+kind)
	if err != nil {
		return nil, nil, false
	}
	list, err := run.Run(ctx, pactl, "list", kind+"s")
	if err != nil {
		return nil, nil, false
	}
	d, others := parsePactl(string(list), string(def))
	return d, others, true
}

// pipeSide: o aparelho padrão de um lado; nil: não há. Sem placa de som, o PipeWire põe uma saída que não toca nada, e, sem microfone, dá a
// própria saída no lugar dele.
func pipeSide(ctx context.Context, side string) *Device {
	alias, class := "@DEFAULT_AUDIO_SINK@", "Audio/Sink"
	if side == Mic {
		alias, class = "@DEFAULT_AUDIO_SOURCE@", "Audio/Source"
	}
	node, err := run.Run(ctx, wpctl, "inspect", alias)
	if err != nil {
		return nil
	}
	p := parseNode(string(node))
	if kind := p["media.class"]; kind != "Audio/Duplex" && !strings.HasPrefix(kind, class) || strings.HasPrefix(p["node.name"], "auto_null") {
		return nil
	}
	d := &Device{Volume: -1}
	if out, err := run.Run(ctx, wpctl, "get-volume", alias); err == nil {
		d = cmp.Or(parseWpctl(string(out)), d)
	}
	d.Name = cmp.Or(p["node.description"], p["node.nick"], p["node.name"])
	return d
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

func open(_ context.Context, page string) error { return deskset.Open(page) }
