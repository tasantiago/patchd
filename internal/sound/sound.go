// Package sound diz por onde o som sai e entra neste computador, e se a câmera está lá (docs/resolver.md). Roda
// na Central, com a conta da pessoa; só lê o estado: nada é gravado, e nenhum microfone ou câmera é aberto.
package sound

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Device é o aparelho que o computador usa para ouvir ou para falar.
type Device struct {
	Name   string
	Muted  bool
	Volume int // 0 a 100; negativo: não se sabe
}

// Quem não deixa os programas usarem o microfone ou a câmera.
const (
	Allowed    = ""
	DeniedHere = "conta"      // desligado nas configurações da pessoa: ela mesma liga
	DeniedAll  = "computador" // desligado para todos: precisa de um administrador
)

// Camera é uma câmera deste computador.
type Camera struct {
	Name    string
	Problem string // vazio: pronta para usar
}

// State é o que se leu. Um *Read falso: aquilo não deu para ler, e nada se afirma sobre ele.
type State struct {
	OutRead, MicRead, CamRead bool
	Out, Mic                  *Device  // o padrão do sistema; nil: não há nenhum
	Others                    []string // as outras saídas de som ligadas
	MutedApps                 []string // os programas sem som no mixer de volume
	MicAccess, CamAccess      string
	Cameras                   []Camera
	CamUse                    []string // os programas com a câmera aberta agora
	Settings                  bool     // o sistema tem as telas do OpenSettings
}

// Os lados: em Unmute (só som e microfone) e nas telas de OpenSettings.
const (
	Out = "som"
	Mic = "microfone"
	Cam = "camera"
)

var ErrUnsupported = errors.New("não dá para fazer isto neste sistema")

const (
	// Audible: Unmute sobe o volume até aqui, se está abaixo. Menos do que isto parece desligado.
	Audible   = 40
	readLimit = 15 * time.Second
	maxListed = 8
)

// Read lê o estado de agora.
func Read(ctx context.Context) State {
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	return read(ctx)
}

// Unmute liga o som (Out) ou o microfone (Mic), e sobe o volume que está perto de zero.
func Unmute(ctx context.Context, side string) error {
	if side != Out && side != Mic {
		return ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(ctx, readLimit)
	defer cancel()
	return unmute(ctx, side)
}

// OpenSettings abre a tela do sistema que cuida disto, na sessão da pessoa.
func OpenSettings(ctx context.Context, side string) error {
	page := settings[side]
	if page == "" {
		return ErrUnsupported
	}
	return open(ctx, page)
}

// --- o que os comandos de cada sistema respondem ---------------------------------------

// parseVolume: "front-left: 26214 /  40% / -23.88 dB, ..." do pactl. Negativo: não diz.
func parseVolume(s string) int {
	for _, f := range strings.Fields(s) {
		if n, ok := strings.CutSuffix(f, "%"); ok {
			if v, err := strconv.Atoi(n); err == nil && v >= 0 {
				return min(v, 100)
			}
		}
	}
	return -1
}

// parsePactl lê a lista longa do pactl (sinks ou sources): o aparelho padrão, e o nome dos outros. O padrão que é
// só um substituto ("auto_null") ou a cópia de uma saída (".monitor") não é um aparelho.
func parsePactl(list, def string) (d *Device, others []string) {
	def = strings.TrimSpace(def)
	cur, name := Device{}, ""
	done := func() {
		switch {
		case name == "" || strings.HasSuffix(name, ".monitor") || strings.HasPrefix(name, "auto_null"):
		case name == def:
			c := cur
			d = &c
		default:
			others = append(others, cur.Name)
		}
		cur, name = Device{Volume: -1}, ""
	}
	for l := range strings.Lines(list) {
		k, v, ok := strings.Cut(strings.TrimSpace(l), ":")
		if !ok {
			continue
		}
		switch v = strings.TrimSpace(v); k {
		case "Name":
			done()
			name, cur.Name = v, v
		case "Description":
			cur.Name = cmp.Or(v, cur.Name)
		case "Mute":
			cur.Muted = v == "yes"
		case "Volume":
			cur.Volume = parseVolume(v)
		}
	}
	done()
	return d, others
}

// parseWpctl: "Volume: 0.40 [MUTED]".
func parseWpctl(s string) *Device {
	rest, ok := strings.CutPrefix(strings.TrimSpace(s), "Volume:")
	f := strings.Fields(rest)
	if !ok || len(f) == 0 {
		return nil
	}
	v, err := strconv.ParseFloat(f[0], 64)
	if err != nil || !(v >= 0 && v <= 100) {
		return nil
	}
	return &Device{Volume: min(int(v*100+0.5), 100), Muted: strings.Contains(rest, "MUTED")}
}

// parseNode lê o "wpctl inspect": "  * node.description = \"Fone Jabra\"".
func parseNode(s string) map[string]string {
	out := map[string]string{}
	for l := range strings.Lines(s) {
		k, v, ok := strings.Cut(strings.TrimLeft(l, " *\t"), " = ")
		if ok {
			out[k] = strings.Trim(strings.TrimSpace(v), `"`)
		}
	}
	return out
}

var sinkLine = regexp.MustCompile(`^\d+\. (.+?)\s+\[vol: [\d.]+(?: MUTED)?\]$`)

// otherSinks lê, do "wpctl status", as saídas que não são a padrão (a que tem o asterisco).
func otherSinks(s string) (out []string) {
	audio, sinks := false, false
	for l := range strings.Lines(s) {
		bare := strings.TrimSpace(strings.TrimLeft(l, " │├└─"))
		switch {
		case bare == "Audio":
			audio = true
		case bare == "Video", bare == "Settings":
			audio = false
		case strings.HasSuffix(bare, ":"):
			sinks = bare == "Sinks:"
		case audio && sinks:
			if m := sinkLine.FindStringSubmatch(bare); m != nil && len(out) < maxListed {
				out = append(out, m[1])
			}
		}
	}
	return out
}

// parseVolumeSettings: "output volume:50, input volume:75, alert volume:100, output muted:false" do macOS. O que
// falta (a saída digital não tem volume) vem negativo.
func parseVolumeSettings(s string) (out, in int, muted, ok bool) {
	out, in = -1, -1
	for part := range strings.SplitSeq(s, ",") {
		k, v, found := strings.Cut(strings.TrimSpace(part), ":")
		if !found {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(v))
		switch strings.TrimSpace(k) {
		case "output volume":
			if ok = true; err == nil {
				out = n
			}
		case "input volume":
			if err == nil {
				in = n
			}
		case "output muted":
			muted = strings.TrimSpace(v) == "true"
		}
	}
	return out, in, muted, ok
}

// appOf: o programa do registro de uso do Windows: "C:#Program Files#Zoom#bin#Zoom.exe" ou "MSTeams_8wekyb3d8bbwe".
func appOf(key string) string {
	if i := strings.LastIndexByte(key, '#'); i >= 0 {
		return key[i+1:]
	}
	name, _, _ := strings.Cut(key, "_")
	if i := strings.LastIndexByte(name, '.'); i >= 0 { // "Microsoft.WindowsCamera"
		name = name[i+1:]
	}
	return cmp.Or(name, key)
}
