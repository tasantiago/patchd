package sound

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

type comandos map[string]string

func (c comandos) Run(_ context.Context, bin string, args ...string) ([]byte, error) {
	if out, ok := c[strings.TrimPrefix(bin, "/usr/bin/")+" "+strings.Join(args, " ")]; ok {
		return []byte(out), nil
	}
	return nil, errors.New("não existe")
}

func no(classe, nome, descricao string) string {
	return "id 34, type PipeWire:Interface:Node\n  * media.class = \"" + classe + "\"\n  * node.description = \"" + descricao + "\"\n  * node.name = \"" + nome + "\"\n"
}

func TestSomDoLinux(t *testing.T) {
	antes := run
	t.Cleanup(func() { run = antes })
	const saida, mic = "wpctl inspect @DEFAULT_AUDIO_SINK@", "wpctl inspect @DEFAULT_AUDIO_SOURCE@"
	for nome, c := range map[string]struct {
		cmd  comandos
		quer State
	}{
		"nada responde": {comandos{}, State{}},
		// O Ubuntu 24.04 sem placa: a saída que não toca nada, e ela mesma no lugar do microfone.
		"PipeWire sem placa": {comandos{"wpctl status": "Audio\n ├─ Sinks:\n │  *   34. Dummy Output                        [vol: 1.00]\n", saida: no("Audio/Sink", "auto_null", "Dummy Output"), mic: no("Audio/Sink", "auto_null", "Dummy Output"),
			"wpctl get-volume @DEFAULT_AUDIO_SINK@": "Volume: 1.00\n", "wpctl get-volume @DEFAULT_AUDIO_SOURCE@": "Volume: 1.00\n"}, State{OutRead: true, MicRead: true}},
		// O 26.04: o comando do aparelho falha, e o do estado responde.
		"PipeWire novo sem placa": {comandos{"wpctl status": "Audio\n ├─ Sinks:\n"}, State{OutRead: true, MicRead: true}},
		// O computador de mesa sem microfone: o PipeWire dá a cópia da saída.
		"PipeWire sem microfone": {comandos{"wpctl status": statusWpctl, saida: no("Audio/Sink", "alsa_output.pci", "Alto-falantes"), mic: no("Audio/Sink", "alsa_output.pci", "Alto-falantes"),
			"wpctl get-volume @DEFAULT_AUDIO_SINK@": "Volume: 0.40 [MUTED]\n"}, State{OutRead: true, MicRead: true, Out: &Device{"Alto-falantes", true, 40}, Others: []string{"HDMI / DisplayPort - sala 3"}}},
		"PipeWire inteiro": {comandos{"wpctl status": "Audio\n", saida: no("Audio/Sink", "alsa_output.usb", "Fone Jabra"), mic: no("Audio/Source", "alsa_input.usb", "Fone Jabra"),
			"wpctl get-volume @DEFAULT_AUDIO_SOURCE@": "Volume: 0.10\n"}, State{OutRead: true, MicRead: true, Out: &Device{"Fone Jabra", false, -1}, Mic: &Device{"Fone Jabra", false, 10}}},
		"PulseAudio": {comandos{"pactl get-default-sink": "alsa_output.usb-Jabra\n", "pactl list sinks": listaPactl, "pactl get-default-source": "alsa_output.usb-Jabra.monitor\n",
			"pactl list sources": "Source #1\n\tName: alsa_output.usb-Jabra.monitor\n\tMute: no\n"}, State{OutRead: true, MicRead: true, Out: &Device{"Fone Jabra: sala 3", true, 15}, Others: []string{"Monitor HDMI"}}},
	} {
		run = c.cmd
		g := read(t.Context())
		if g.Cameras, g.CamRead = nil, false; !reflect.DeepEqual(g, c.quer) {
			t.Errorf("%s:\n%+v %+v %+v\nquer %+v %+v %+v", nome, g, g.Out, g.Mic, c.quer, c.quer.Out, c.quer.Mic)
		}
	}
}
