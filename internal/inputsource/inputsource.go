// Package inputsource lê as fontes de entrada do GNOME (org.gnome.desktop.input-sources): os arranjos do teclado e os métodos de escrita que a
// pessoa tem, e qual está em uso. O GNOME não diz qual é: guarda só a lista das usadas, e a atualiza quando a pessoa troca pelo atalho ou pelo
// menu. A Tela remota precisa disto para acertar as teclas, e a Central, para contar em que idioma o teclado está.
package inputsource

import (
	"regexp"
	"slices"
	"strings"
)

// Source é uma fonte: o tipo ("xkb", "ibus") e o nome ("br", "us+intl").
type Source struct{ Kind, ID string }

func (s Source) String() string { return "('" + s.Kind + "', '" + s.ID + "')" }

var item = regexp.MustCompile(`\('([^']*)', '([^']*)'\)`)

// Parse lê "[('xkb', 'br'), ('xkb', 'us+intl')]".
func Parse(v string) (out []Source) {
	for _, m := range item.FindAllStringSubmatch(v, -1) {
		out = append(out, Source{m[1], m[2]})
	}
	return out
}

// Format escreve a lista como o gsettings a lê.
func Format(l []Source) string {
	s := make([]string, len(l))
	for i, x := range l {
		s[i] = x.String()
	}
	return "[" + strings.Join(s, ", ") + "]"
}

// Current é a posição, em sources, da que está em uso; -1: não há nenhuma. A conta é a do próprio GNOME: das usadas, só valem as que ainda estão
// na lista, e só se sobrarem duas ou mais; senão, vale a primeira da lista.
func Current(sources, used []Source) int {
	used = slices.DeleteFunc(slices.Clone(used), func(s Source) bool { return !slices.Contains(sources, s) })
	switch {
	case len(sources) == 0:
		return -1
	case len(used) > 1:
		return slices.Index(sources, used[0])
	}
	return 0
}
