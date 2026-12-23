package protocol

import (
	"strings"
	"testing"
)

func TestMacApp(t *testing.T) {
	for _, p := range []string{"/Applications/Leitor.app", "/Applications/Fabricante 2026/Leitor 2026.app", "/Applications/Utilities/Leitor.app", "/Applications/\u200eWhatsApp.app", "/Applications/a..b.app"} {
		if !MacApp(p) {
			t.Errorf("recusou %q", p)
		}
	}
	for _, p := range []string{"", "/Applications", "/Applications/", "/Applications/.app", "/Applications/..app", "/Applications/Leitor", "/Applications/.escondido.app", "/Applications//Leitor.app",
		"/Applications/../Leitor.app", "/Applications/../../Users/ana.souza/Leitor.app", "/Applications/./Leitor.app", "/Applications/Leitor.app/", "/Applications/A.app/B.app", "/Applications/A/B/C.app",
		"/Applications/A.app/Contents/B.app", "/System/Applications/Calculator.app", "/Users/ana.souza/Applications/Leitor.app", "Applications/Leitor.app", "/applications/Leitor.app",
		"/Applications/Lei\ntor.app", "/Applications/Lei\x00tor.app", "/Applications/" + strings.Repeat("a", 500) + ".app", "pkgutil (recibo de instalação)"} {
		if MacApp(p) {
			t.Errorf("aceitou %q", p)
		}
	}
}
