package sound

import (
	"errors"
	"os"
	"slices"
	"testing"
)

const listaPactl = `Sink #48
	State: SUSPENDED
	Name: alsa_output.pci-0000_00_1f.3.hdmi-stereo
	Description: Monitor HDMI
	Mute: no
	Volume: front-left: 65536 / 100% / 0.00 dB,   front-right: 65536 / 100% / 0.00 dB
	        balance 0.00
	Base Volume: 65536 / 100% / 0.00 dB
	Ports:
		hdmi: HDMI (type: HDMI, priority: 5900)
Sink #51
	State: RUNNING
	Name: alsa_output.usb-Jabra
	Description: Fone Jabra: sala 3
	Mute: yes
	Volume: front-left: 9830 /  15% / -49.43 dB
	Properties:
		device.description = "Fone Jabra"
Sink #60
	Name: auto_null
	Description: Dummy Output
	Mute: no
	Volume: mono: 65536 / 100% / 0.00 dB
`

func TestAparelhosDoPactl(t *testing.T) {
	d, outros := parsePactl(listaPactl, "alsa_output.usb-Jabra\n")
	if d == nil || *d != (Device{"Fone Jabra: sala 3", true, 15}) || !slices.Equal(outros, []string{"Monitor HDMI"}) {
		t.Errorf("%+v %v", d, outros)
	}
	if d, _ := parsePactl(listaPactl, "auto_null"); d != nil {
		t.Errorf("o substituto não é um aparelho: %+v", d)
	}
	if d, _ := parsePactl("Source #1\n\tName: alsa_output.usb-Jabra.monitor\n\tMute: no\n", "alsa_output.usb-Jabra.monitor"); d != nil {
		t.Errorf("a cópia da saída não é um microfone: %+v", d)
	}
	for _, s := range []string{"", ":", "Name:\nName:", "Volume: x%"} {
		if d, o := parsePactl(s, ""); d != nil || len(o) != 0 {
			t.Errorf("%q: %+v %v", s, d, o)
		}
	}
}

func TestVolumes(t *testing.T) {
	for s, quer := range map[string]int{"mono: 26214 /  40% / -23.88 dB": 40, "150%": 100, "-5%": -1, "": -1, "x%": -1} {
		if g := parseVolume(s); g != quer {
			t.Errorf("%q: %d", s, g)
		}
	}
	if d := parseWpctl("Volume: 0.40 [MUTED]\n"); d == nil || *d != (Device{"", true, 40}) {
		t.Errorf("%+v", d)
	}
	if d := parseWpctl("Volume: 1.20"); d == nil || d.Volume != 100 || d.Muted {
		t.Errorf("%+v", d)
	}
	for _, s := range []string{"", "Volume:", "Volume: NaN", "Volume: -1", "Volume: 1e300", "erro"} {
		if d := parseWpctl(s); d != nil {
			t.Errorf("%q: %+v", s, d)
		}
	}
	if o, i, m, ok := parseVolumeSettings("output volume:50, input volume:75, alert volume:100, output muted:true\n"); o != 50 || i != 75 || !m || !ok {
		t.Error(o, i, m, ok)
	}
	if o, i, m, ok := parseVolumeSettings("output volume:missing value, input volume:missing value, alert volume:100, output muted:missing value"); o != -1 || i != -1 || m || !ok {
		t.Error(o, i, m, ok)
	}
	if _, _, _, ok := parseVolumeSettings("erro"); ok {
		t.Error("não é isso")
	}
}

const statusWpctl = `PipeWire 'pipewire-0' [1.0.5, ana@pc, cookie:541197503]
 └─ Clients:
        32. xdg-desktop-portal                  [1.0.5, ana@pc, pid:5656]

Audio
 ├─ Devices:
 │      45. Built-in Audio                      [alsa]
 │  
 ├─ Sinks:
 │      51. HDMI / DisplayPort - sala 3         [vol: 0.40 MUTED]
 │  *   53. Built-in Audio Analog Stereo        [vol: 0.74]
 │  
 ├─ Sources:
 │  *   54. Built-in Audio Analog Stereo        [vol: 1.00]
 │      55. Webcam C920                         [vol: 1.00]
 │  
 └─ Streams:

Video
 ├─ Sinks:
 │      70. Outra coisa                         [vol: 1.00]

Settings
 └─ Default Configured Node Names:
         0. Audio/Sink    alsa_output.pci-0000_00_1f.3.analog-stereo
`

func TestAparelhosDoWpctl(t *testing.T) {
	if g := otherSinks(statusWpctl); !slices.Equal(g, []string{"HDMI / DisplayPort - sala 3"}) {
		t.Errorf("só as outras saídas de som: %q", g)
	}
	if g := otherSinks("lixo\n │ Sinks:\n 1. x [vol: 1]"); g != nil {
		t.Errorf("%q", g)
	}
	p := parseNode("id 53, type PipeWire:Interface:Node\n    alsa.card = \"0\"\n  * node.description = \"Fone \"Jabra\" = sala 3\"\n  * node.name = \"alsa_output\"\n")
	if p["alsa.card"] != "0" || p["node.description"] != `Fone "Jabra" = sala 3` || p["node.name"] != "alsa_output" || len(p) != 3 {
		t.Errorf("%q", p)
	}
}

func TestProgramaDoRegistroDeUso(t *testing.T) {
	for k, quer := range map[string]string{`C:#Program Files#Zoom#bin#Zoom.exe`: "Zoom.exe", "MSTeams_8wekyb3d8bbwe": "MSTeams", "Microsoft.WindowsCamera_8wekyb3d8bbwe": "WindowsCamera", "_": "_", "": ""} {
		if g := appOf(k); g != quer {
			t.Errorf("%q: %q", k, g)
		}
	}
}

// Este computador, seja qual for: a leitura não trava nem inventa. Nada é mudado.
func TestSomDeVerdade(t *testing.T) {
	s := Read(t.Context())
	t.Logf("saída (lida: %v): %+v; outras: %v; mudos no mixer: %v", s.OutRead, s.Out, s.Others, s.MutedApps)
	t.Logf("microfone (lido: %v): %+v %q", s.MicRead, s.Mic, s.MicAccess)
	t.Logf("câmeras (lidas: %v): %+v %q, em uso por %v", s.CamRead, s.Cameras, s.CamAccess, s.CamUse)
	for _, d := range []*Device{s.Out, s.Mic} {
		if d != nil && (d.Volume > 100 || d.Volume < -1) {
			t.Errorf("volume: %+v", d)
		}
	}
	if s.Out != nil && !s.OutRead || s.Mic != nil && !s.MicRead {
		t.Error("achou sem ler")
	}
	if err := Unmute(t.Context(), "tudo"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("lado inventado: %v", err)
	}
	if err := OpenSettings(t.Context(), "https://exemplo.org"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("tela inventada: %v", err)
	}
}

// Liga o som e o microfone deste computador. Só onde ele é descartável, como no CI.
func TestLigarOSomDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TEST_CORRECOES") != "1" {
		t.Skip("muda o volume do computador: PATCHD_TEST_CORRECOES=1")
	}
	for _, lado := range []string{Out, Mic} {
		aparelho := func() *Device {
			if s := Read(t.Context()); lado == Mic {
				return s.Mic
			} else {
				return s.Out
			}
		}
		antes := aparelho()
		if antes == nil {
			t.Logf("%s: nenhum neste computador", lado)
			continue
		}
		if err := Unmute(t.Context(), lado); err != nil {
			t.Fatalf("%s: %v", lado, err)
		}
		depois := aparelho()
		t.Logf("%s: %+v, depois %+v", lado, antes, depois)
		if depois == nil || depois.Muted || depois.Volume >= 0 && depois.Volume < Audible {
			t.Errorf("%s: continua sem som: %+v", lado, depois)
		}
	}
}
