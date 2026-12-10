package protocol

import (
	"strings"
	"testing"
)

func TestEntradasDaTela(t *testing.T) {
	for _, c := range []struct {
		in ScreenInput
		ok bool
	}{
		{ScreenInput{Kind: ScreenClick, X: 10, Y: 20, Button: ScreenLeft}, true},
		{ScreenInput{Kind: ScreenClick, X: 0, Y: 0, Button: ScreenDouble}, true},
		{ScreenInput{Kind: ScreenClick, X: -1, Y: 0, Button: ScreenLeft}, false},
		{ScreenInput{Kind: ScreenClick, X: 1, Y: 1, Button: "meio"}, false},
		{ScreenInput{Kind: ScreenKey, Key: "ctrl+c"}, true},
		{ScreenInput{Kind: ScreenKey, Key: "ctrl+alt+del"}, false},
		{ScreenInput{Kind: ScreenText, Text: "olá, mundo"}, true},
		{ScreenInput{Kind: ScreenText, Text: ""}, false},
		{ScreenInput{Kind: ScreenText, Text: "linha\nduas"}, false},
		{ScreenInput{Kind: ScreenText, Text: strings.Repeat("a", MaxScreenText+1)}, false},
		{ScreenInput{Kind: ScreenScroll, Delta: -3}, true},
		{ScreenInput{Kind: ScreenScroll, Delta: 0}, false},
		{ScreenInput{Kind: ScreenScroll, Delta: 50}, false},
		{ScreenInput{Kind: "arrastar"}, false},
	} {
		if (c.in.Check() == nil) != c.ok {
			t.Errorf("%+v: esperado %v", c.in, c.ok)
		}
	}
	for s, ok := range map[string]bool{"1920x1080": true, "16x16": true, "15x100": false, "1920": false, "ax1": false, "99999x10": false, "1920x1080x2": false} {
		if _, _, got := ParseScreenSize(s); got != ok {
			t.Errorf("tamanho %q: esperado %v", s, ok)
		}
	}
	if w, h, _ := ParseScreenSize(ScreenSize(1280, 720)); w != 1280 || h != 720 {
		t.Error("ida e volta do tamanho")
	}
}
