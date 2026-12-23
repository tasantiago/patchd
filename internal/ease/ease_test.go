package ease

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestNumeroDoArranjo(t *testing.T) {
	curtos := map[uint32]string{0x11: "00010416", 1: "00020409"}
	for hkl, quer := range map[uint32]string{0x04160416: "00000416", 0xf0110416: "00010416", 0xf0010409: "00020409", 0xf0010416: "00020409", 0x04090416: "00000409", 0xe0010411: "e0010411", 0xf0990416: ""} {
		if got := layoutNumber(hkl, curtos); got != quer {
			t.Errorf("%08x: %s, era %s", hkl, got, quer)
		}
	}
	if layoutNames["00010416"] != "Português (Brasil ABNT2)" {
		t.Error("o nome")
	}
}

func TestQualTecladoOferecer(t *testing.T) {
	br, br2, us := Layout{"1", "Português (Brasil ABNT2)", true}, Layout{"2", "Português (Brasil ABNT)", true}, Layout{"3", "Inglês (Estados Unidos)", false}
	for _, c := range []struct {
		nome, quer string
		s          State
	}{
		{"em inglês, com o do Brasil", "1", State{Layout: &us, Others: []Layout{br, br2}, CanUse: true}},
		{"no do Brasil, com o inglês", "3", State{Layout: &br, Others: []Layout{br2, us}, CanUse: true}},
		{"só o do Brasil", "", State{Layout: &br, Others: []Layout{br2}, CanUse: true}},
		{"não dá para trocar", "", State{Layout: &us, Others: []Layout{br}}},
		{"não se sabe", "", State{Others: []Layout{br}, CanUse: true}},
	} {
		if l, ok := c.s.Best(); l.ID != c.quer || ok != (c.quer != "") {
			t.Errorf("%s: %+v %v", c.nome, l, ok)
		}
	}
}

func TestSoOQueSeEntende(t *testing.T) {
	agora := Layout{"1", " Português\t(Brasil ABNT2) ", true}
	s := State{On: []string{Sticky, "calc.exe", Gray}, Layout: &agora, Others: []Layout{agora, {ID: "2", Name: "Inglês\n(EUA)"}, {ID: "2", Name: "de novo"}, {ID: "3"}, {ID: "4", Name: strings.Repeat("a", 500)}}}
	for i := range 20 {
		s.Others = append(s.Others, Layout{ID: fmt.Sprint("x", i), Name: "X"})
	}
	s = neat(s)
	if !slices.Equal(s.On, []string{Sticky, Gray}) || s.Layout.Name != "Português (Brasil ABNT2)" || len(s.Others) != maxLayouts || s.Others[0].Name != "Inglês (EUA)" || s.Others[1].ID != "4" || len(s.Others[1].Name) > 61 {
		t.Errorf("%+v %+v", s, *s.Layout)
	}
	if !s.Has(Gray) || s.Has(Magnifier) {
		t.Error("o que está ligado")
	}
}

func TestLeOsComandosDoMac(t *testing.T) {
	saida := `{
    closeViewZoomedIn = 1;
    grayscale = 0;
    slowKey = 1;
    stickyKey = 0;
    "whiteOnBlack" = 1;
}
`
	nomes := map[string]string{"slowKey": SlowKeys, "stickyKey": Sticky, "closeViewZoomedIn": Magnifier, "grayscale": Gray}
	if l := parseFlags(saida, nomes); !slices.Equal(l, []string{SlowKeys, Magnifier}) {
		t.Errorf("%v", l)
	}
	saida = `(
        {
        InputSourceKind = "Keyboard Layout";
        "KeyboardLayout ID" = 128;
        "KeyboardLayout Name" = "Brazilian - ABNT2";
    },
        {
        "KeyboardLayout Name" = ABC;
    }
)
`
	if l := parseMacLayouts(saida); fmt.Sprint(l) != "[{Brazilian - ABNT2 Brazilian - ABNT2 true} {ABC ABC false}]" {
		t.Errorf("%v", l)
	}
}

// Só o que está na lista: nada do que vem da página chega ao sistema.
func TestSoALista(t *testing.T) {
	ctx := context.Background()
	for _, x := range []string{"", "x", "filtragem ", "../filtragem"} {
		if err := Off(ctx, x); !errors.Is(err, ErrUnknown) {
			t.Errorf("%q: %v", x, err)
		}
	}
	if err := Use(ctx, "deadbeef"); !errors.Is(err, ErrUnknown) {
		t.Errorf("arranjo que a conta não tem: %v", err)
	}
	if err := Open(ctx, "calc.exe"); !errors.Is(err, ErrUnsupported) {
		t.Errorf("tela que não existe: %v", err)
	}
}

func TestLeituraDeVerdade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	s := Read(ctx)
	t.Logf("%+v", s)
	if s.Layout != nil {
		t.Logf("teclado: %+v", *s.Layout)
	}
	for _, x := range append(slices.Clone(s.On), s.CanOff...) {
		if !slices.Contains(Features, x) {
			t.Errorf("fora da lista: %s", x)
		}
	}
	for _, l := range s.Others {
		if l.Name == "" || l.ID == "" || s.Layout != nil && l.ID == s.Layout.ID || strings.ContainsAny(l.Name, "\n\t") {
			t.Errorf("%+v", l)
		}
	}
}
