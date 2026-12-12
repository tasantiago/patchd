package protocol

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// A limpeza da sugestão é estável (limpar de novo não muda) e o que passa na conferência está
// nos limites, em caracteres, sem controle no nome e sem espaço nas pontas.
func FuzzSugestao(f *testing.F) {
	for _, s := range [][2]string{{"Editor de diagramas", "Para os fluxos\r\ndo setor"}, {"  a  b ", "\n\n x \r\n"}, {"é\u200b", "\x00"}, {"\xff\xfe", "ok"}} {
		f.Add(s[0], s[1])
	}
	u := SelfServiceUser{Account: `EXEMPLO\ana`, Groups: []string{}}
	f.Fuzz(func(t *testing.T, name, detail string) {
		n, d := CleanSuggestion(name, detail)
		if n2, d2 := CleanSuggestion(n, d); n2 != n || d2 != d {
			t.Fatalf("limpeza instável: %q→%q, %q→%q", n, n2, d, d2)
		}
		if (SelfServiceSuggestion{SelfServiceUser: u, Name: n, Detail: d}).Check() != nil {
			return
		}
		if c := utf8.RuneCountInString(n); c < MinSuggestionName || c > MaxSuggestionName || utf8.RuneCountInString(d) > MaxSuggestionDetail {
			t.Fatalf("fora dos limites: %q %q", n, d)
		}
		if strings.TrimSpace(n) != n || strings.TrimSpace(d) != d || strings.ContainsAny(n, "\r\n") || strings.Contains(d, "\r") {
			t.Fatalf("pontas ou quebras: %q %q", n, d)
		}
		for _, r := range n + d {
			if r != '\n' && (unicode.IsControl(r) || unicode.Is(unicode.Cf, r)) {
				t.Fatalf("controle passou: %q %q", n, d)
			}
		}
	})
}
