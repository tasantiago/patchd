package smartcard

import (
	"strings"
	"testing"
	"unicode/utf16"
)

func TestListaDoWindows(t *testing.T) {
	for v, quer := range map[string]string{"": "", "\x00": "", "Leitora A\x00Leitora B\x00\x00lixo": "Leitora A|Leitora B", "sem fim": "sem fim"} {
		if g := strings.Join(split(utf16.Encode([]rune(v))), "|"); g != quer {
			t.Errorf("%q: %q", v, g)
		}
	}
}
