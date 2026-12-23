package screens

import (
	"bytes"
	"fmt"
	"strings"
	"testing"
)

func tela(s State) string {
	var out []string
	for _, x := range s.Screens {
		l := x.Label()
		if x.Own {
			l += " (do notebook)"
		}
		if !x.Active {
			l += " parada"
		}
		out = append(out, l)
	}
	return strings.Join(out, " | ") + " [" + s.Mode + "]"
}

func edid(nome string) []byte {
	b := make([]byte, 128)
	copy(b, "\x00\xff\xff\xff\xff\xff\xff\x00")
	copy(b[72:], append([]byte{0, 0, 0, 0xfc, 0}, append([]byte(nome), "\n            "...)[:13]...))
	return b
}

func TestJuntaAsTelas(t *testing.T) {
	nomes := map[point]string{{1, 0, 7}: "EPSON\t  PJ", {1, 0, 9}: "Dell"}
	p := func(source, target, tech uint32, there bool) route {
		return route{source: point{1, 0, source}, target: point{1, 0, target}, tech: tech, there: there}
	}
	const interna, hdmi, vga = 0x80000000, 5, 0
	for _, c := range []struct {
		nome, quer  string
		active, all []route
	}{
		{"só o notebook", " (do notebook) []", []route{p(0, 1, interna, true)}, []route{p(0, 1, interna, true), p(1, 1, interna, true), p(0, 7, hdmi, false)}},
		{"o projetor ligado e parado", " (do notebook) | EPSON PJ, pelo HDMI parada []", []route{p(0, 1, interna, true)}, []route{p(0, 1, interna, true), p(0, 7, hdmi, true), p(1, 7, hdmi, true)}},
		{"repetindo", " (do notebook) | EPSON PJ, pelo HDMI [repetir]", []route{p(0, 1, interna, true), p(0, 7, hdmi, true)}, nil},
		{"estendendo, com uma terceira parada", " (do notebook) | EPSON PJ, pelo HDMI | Dell, pelo VGA parada [estender]", []route{p(0, 1, interna, true), p(1, 7, hdmi, true)}, []route{p(0, 9, vga, true)}},
		{"nenhuma", " []", nil, nil},
	} {
		if g := tela(join(c.active, c.all, func(r route, x *Screen) { x.Name = nomes[r.target] })); g != c.quer {
			t.Errorf("%s: %q, quero %q", c.nome, g, c.quer)
		}
	}
	var muitas []route
	for i := range uint32(30) {
		muitas = append(muitas, p(i, i, hdmi, true))
	}
	if s := join(muitas, nil, func(_ route, x *Screen) { x.Name = strings.Repeat("x", 500) }); len(s.Screens) != maxScreens || len(s.Screens[0].Name) > 60 {
		t.Errorf("%d", len(s.Screens))
	}
	for rotation, quer := range map[uint32]int{0: 0, 1: 0, 2: 90, 3: 180, 4: 270, 5: 0} {
		r := p(0, 7, hdmi, true)
		r.rotation = rotation
		if s := join([]route{r}, nil, func(route, *Screen) {}); s.Screens[0].Turned != quer {
			t.Errorf("rotação %d: %d graus", rotation, s.Screens[0].Turned)
		}
		if s := join(nil, []route{r}, func(route, *Screen) {}); s.Screens[0].Turned != 0 {
			t.Error("a que não está em uso não está virada")
		}
	}
	for quer, x := range map[bool]Screen{true: {Size: Size{1024, 768}, Best: Size{1920, 1080}}, false: {Size: Size{1600, 900}, Best: Size{1920, 1080}}} {
		if x.Small() != quer {
			t.Errorf("%v: %v", x.Size, x.Small())
		}
	}
	if (Screen{Best: Size{1920, 1080}}).Small() || (Screen{Size: Size{800, 600}}).Small() || (Size{800, 600}).String() != "800 × 600" {
		t.Error("sem saber o tamanho, não se diz nada")
	}
	for tech, quer := range map[uint32]string{0: "VGA", 4: "DVI", 5: "HDMI", 10: "DisplayPort ou USB-C", 15: "Miracast (sem fio)", 16: "adaptador USB", 99: ""} {
		if g, own := winPlug(tech); g != quer || own {
			t.Errorf("%d: %q %v", tech, g, own)
		}
	}
	if s := (Screen{Plug: "HDMI"}).Label(); s != "a do HDMI" {
		t.Error(s)
	}
}

func TestNomeEConector(t *testing.T) {
	for b, quer := range map[string]string{string(edid("EPSON PJ")): "EPSON PJ", "": "", string(bytes.Repeat([]byte{0}, 128)): "", string(edid("a\x01b")): "ab"} {
		if g := edidName([]byte(b)); g != quer {
			t.Errorf("%q, quero %q", g, quer)
		}
	}
	for c, quer := range map[string]string{"card0-VGA-1": "VGA false", "card0-LVDS-1": " true", "card0-DVI-I-1": "DVI false", "card1-Virtual-1": " false", "x": " false"} {
		if p, own := plugOf(c); fmt.Sprintf("%s %v", p, own) != quer {
			t.Errorf("%s: %q %v", c, p, own)
		}
	}
}

func TestTelasDoMac(t *testing.T) {
	const um = `{"SPDisplaysDataType":[{"_name":"Apple M2","spdisplays_ndrvs":[{"_name":"Color LCD","spdisplays_connection_type":"spdisplays_internal","spdisplays_main":"spdisplays_yes","spdisplays_mirror":"spdisplays_off"}%s]}]}`
	const tv = `,{"_name":"LG TV","spdisplays_mirror":"%s"}`
	for x, quer := range map[string]string{fmt.Sprintf(um, ""): "Color LCD (do notebook) []", fmt.Sprintf(um, fmt.Sprintf(tv, "spdisplays_on")): "Color LCD (do notebook) | LG TV [repetir]", fmt.Sprintf(um, fmt.Sprintf(tv, "spdisplays_off")): "Color LCD (do notebook) | LG TV [estender]", `{}`: " []"} {
		if s, err := parseProfiler([]byte(x)); err != nil || tela(s) != quer {
			t.Errorf("%q %v, quero %q", tela(s), err, quer)
		}
	}
	if _, err := parseProfiler([]byte("x")); err == nil {
		t.Error("lixo")
	}
}

// Neste computador: lê de verdade, sem mudar nada; o modo que não existe é recusado.
func TestTelasDeVerdade(t *testing.T) {
	s, err := Read(t.Context())
	t.Logf("%s remota=%v troca=%v (%v)", tela(s), s.Remote, s.CanSet, err)
	if len(s.Screens) > maxScreens || s.Active()+len(s.Idle()) != len(s.Screens) {
		t.Errorf("%+v", s)
	}
	for _, x := range s.Screens {
		t.Logf("%+v", x)
		if x.Active && x.Device != "" && (x.Size.W <= 0 || x.Size.H <= 0) {
			t.Errorf("em uso, e sem tamanho: %+v", x)
		}
	}
	if err := Set(t.Context(), "apagar"); err == nil {
		t.Error("modo que não existe")
	}
	for _, d := range []string{"", "DISPLAY99", `DISPLAY1\Monitor0`} {
		if err := Upright(t.Context(), d); err == nil {
			t.Errorf("tela que não existe: %q", d)
		}
	}
}
