// Package screens diz quais telas o computador vê e como as usa, para "O projetor ou o segundo monitor não aparece" da
// Central (docs/resolver.md), e troca entre repetir e estender, como o Windows+P. Nunca apaga a tela da pessoa: os
// modos "só o computador" e "só a outra" ficam com ela. Também diz a que está virada, e a desvira.
package screens

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/texto"
)

// Os modos que a Central sabe pôr.
const (
	Repeat = "repetir"
	Extend = "estender"
)

// Screen é uma tela ligada no computador.
type Screen struct {
	Name   string // como ela se apresenta: "EPSON PJ"; vazio: não diz
	Plug   string // por onde: "HDMI", "VGA"; vazio: não se sabe
	Own    bool   // a do próprio notebook
	Active bool   // mostra alguma coisa agora
	Device string // DISPLAY1; vazio: não se sabe, e não dá para desvirar
	Turned int    // quantos graus está virada: 90, 180 ou 270
	Size   Size   // o tamanho de agora
	Best   Size   // o que ela pede
}

// Size é a largura e a altura, em pontos; zero: não se sabe.
type Size struct{ W, H int }

func (s Size) String() string { return fmt.Sprintf("%d × %d", s.W, s.H) }

// Small diz se a tela está bem abaixo do tamanho dela: tudo sai grande e borrado.
func (s Screen) Small() bool { return s.Size.W > 0 && s.Size.W*s.Size.H*10 < s.Best.W*s.Best.H*6 }

// State é o que o sistema vê.
type State struct {
	Screens []Screen
	Mode    string // Repeat ou Extend, com duas ou mais em uso; vazio: uma só, ou não se sabe
	Remote  bool   // a sessão é de longe: as telas são as do outro computador
	CanSet  bool   // dá para trocar o modo por aqui
}

// Active conta as em uso.
func (s State) Active() (n int) {
	for _, x := range s.Screens {
		if x.Active {
			n++
		}
	}
	return n
}

// Idle são as que o computador vê e não usa.
func (s State) Idle() []Screen {
	return slices.DeleteFunc(slices.Clone(s.Screens), func(x Screen) bool { return x.Active })
}

// Label: "EPSON PJ, pelo HDMI".
func (s Screen) Label() string {
	switch {
	case s.Name != "" && s.Plug != "":
		return s.Name + ", pelo " + s.Plug
	case s.Plug != "":
		return "a do " + s.Plug
	}
	return s.Name
}

var (
	// ErrUnknown: este sistema não diz quais telas vê.
	ErrUnknown = errors.New("não dá para ver as telas neste computador")
	// ErrMode: o modo não é Repeat nem Extend.
	ErrMode = errors.New("modo de tela desconhecido")
	// ErrUpright: não há tela virada com este nome.
	ErrUpright = errors.New("esta tela não está virada")
)

// Upright desvira uma tela que está virada agora.
func Upright(ctx context.Context, device string) error {
	s, err := Read(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(s.Screens, func(x Screen) bool { return x.Device == device && device != "" && x.Turned != 0 }) {
		return ErrUpright
	}
	return upright(device)
}

const maxScreens = 8

func tidy(l []Screen) []Screen {
	for i := range l {
		l[i].Name = texto.Clip(strings.Join(strings.Fields(texto.Clean(l[i].Name)), " "), 60)
	}
	return l[:min(len(l), maxScreens)]
}

// edidName lê o nome que a tela manda ao computador (o descritor 0xFC do EDID).
func edidName(b []byte) string {
	if len(b) < 128 || string(b[:8]) != "\x00\xff\xff\xff\xff\xff\xff\x00" {
		return ""
	}
	for at := 54; at+18 <= 126; at += 18 {
		if d := b[at : at+18]; d[0] == 0 && d[1] == 0 && d[2] == 0 && d[3] == 0xfc {
			name, _, _ := strings.Cut(string(d[5:]), "\n")
			return strings.Map(func(r rune) rune {
				if r < 0x20 || r > 0x7e {
					return -1
				}
				return r
			}, name)
		}
	}
	return ""
}

// plugOf traduz o conector do Linux: "card1-HDMI-A-1".
func plugOf(connector string) (plug string, own bool) {
	if _, rest, ok := strings.Cut(connector, "-"); ok && strings.HasPrefix(connector, "card") {
		connector = rest
	}
	switch {
	case strings.HasPrefix(connector, "eDP"), strings.HasPrefix(connector, "LVDS"), strings.HasPrefix(connector, "DSI"):
		return "", true
	case strings.HasPrefix(connector, "HDMI"):
		return "HDMI", false
	case strings.HasPrefix(connector, "DP"):
		return "DisplayPort ou USB-C", false
	case strings.HasPrefix(connector, "VGA"):
		return "VGA", false
	case strings.HasPrefix(connector, "DVI"):
		return "DVI", false
	}
	return "", false
}

// parseProfiler lê "system_profiler SPDisplaysDataType -json" do macOS: só vêm as telas em uso.
func parseProfiler(b []byte) (s State, err error) {
	var x struct {
		Cards []struct {
			Displays []struct {
				Name   string `json:"_name"`
				Mirror string `json:"spdisplays_mirror"`
				Kind   string `json:"spdisplays_connection_type"`
			} `json:"spdisplays_ndrvs"`
		} `json:"SPDisplaysDataType"`
	}
	if err := json.Unmarshal(b, &x); err != nil {
		return s, err
	}
	mirrored := false
	for _, c := range x.Cards {
		for _, d := range c.Displays {
			mirrored = mirrored || d.Mirror == "spdisplays_on"
			s.Screens = append(s.Screens, Screen{Name: d.Name, Own: d.Kind == "spdisplays_internal", Active: true})
		}
	}
	if s.Screens = tidy(s.Screens); len(s.Screens) > 1 {
		if s.Mode = Extend; mirrored {
			s.Mode = Repeat
		}
	}
	return s, nil
}

// point é um ponto da placa de vídeo do Windows: de onde a imagem sai, ou a tela a que chega.
type point struct {
	low  uint32
	high int32
	id   uint32
}

// route é uma imagem que vai, ou pode ir, até uma tela.
type route struct {
	source, target point
	tech           uint32 // DISPLAYCONFIG_VIDEO_OUTPUT_TECHNOLOGY
	there          bool   // a tela está ligada
	rotation       uint32 // DISPLAYCONFIG_ROTATION: 1 é em pé; 2, 3 e 4, um quarto de volta a mais cada um
}

// join junta as rotas em uso com todas as possíveis: o que está em all, com a tela ligada, e não em active, o
// computador vê e não usa. Duas telas com a mesma origem mostram a mesma imagem. see completa a tela.
func join(active, all []route, see func(route, *Screen)) (s State) {
	seen, sources := map[point]bool{}, map[point]int{}
	add := func(r route, on bool) {
		if seen[r.target] {
			return
		}
		seen[r.target] = true
		x := Screen{Active: on}
		x.Plug, x.Own = winPlug(r.tech)
		if on && r.rotation >= 2 && r.rotation <= 4 {
			x.Turned = int(r.rotation-1) * 90
		}
		see(r, &x)
		s.Screens = append(s.Screens, x)
	}
	repeated := false
	for _, r := range active {
		add(r, true)
		sources[r.source]++
		repeated = repeated || sources[r.source] > 1
	}
	for _, r := range all {
		if r.there {
			add(r, false)
		}
	}
	if len(active) > 1 {
		if s.Mode = Extend; repeated {
			s.Mode = Repeat
		}
	}
	s.Screens = tidy(s.Screens)
	return s
}

func winPlug(tech uint32) (plug string, own bool) {
	switch tech {
	case 0x80000000, 6, 11, 13: // interna, LVDS, DisplayPort e UDI embutidos
		return "", true
	case 0:
		return "VGA", false
	case 4:
		return "DVI", false
	case 5:
		return "HDMI", false
	case 10:
		return "DisplayPort ou USB-C", false
	case 15:
		return "Miracast (sem fio)", false
	case 16:
		return "adaptador USB", false
	}
	return "", false
}
