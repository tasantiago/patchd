package provision

import (
	"cmp"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/patrimonio"
)

// SuggestName sugere o nome do computador do tombo, no costume da casa: o prefixo e a quantidade de dígitos mais comuns entre os computadores do parque
// cujo nome tem o tombo de um bem do patrimônio. Vazio: não há costume a seguir.
func SuggestName(tombo string, names []string, known func(tombo string) bool) string {
	if tombo == "" {
		return ""
	}
	type pattern struct {
		prefix, suffix string
		width          int
	}
	count := map[pattern]int{}
	for _, n := range names {
		n, _, _ = strings.Cut(strings.ToUpper(strings.TrimSpace(n)), ".")
		// O mais comprido dos que são de um bem: em AND7-041200, o 7 é o andar.
		best := ""
		for _, t := range patrimonio.Tombos(n) {
			if len(t) > len(best) && known(t) {
				best = t
			}
		}
		if t := best; t != "" {
			i := strings.Index(n, t)
			start := i
			for start > 0 && n[start-1] == '0' {
				start--
			}
			end := i + len(t)
			if end < len(n) && n[end] >= '0' && n[end] <= '9' {
				continue // o tombo achado é pedaço de outro número
			}
			width := end - start
			if start == i {
				width = 0 // sem zeros à esquerda: a largura é a do próprio número
			}
			count[pattern{n[:start], n[end:], width}]++
		}
	}
	if len(count) == 0 {
		return ""
	}
	list := make([]pattern, 0, len(count))
	for p := range count {
		list = append(list, p)
	}
	slices.SortFunc(list, func(a, b pattern) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), strings.Compare(a.prefix, b.prefix), strings.Compare(a.suffix, b.suffix), cmp.Compare(b.width, a.width))
	})
	best := list[0]
	// Quem tem o tombo do tamanho certo não mostra os zeros: a largura vem dos que mostram, com o mesmo prefixo.
	if best.width == 0 {
		for _, p := range list {
			if p.prefix == best.prefix && p.suffix == best.suffix && p.width > best.width {
				best.width = p.width
				break
			}
		}
	}
	return best.prefix + strings.Repeat("0", max(best.width-len(tombo), 0)) + tombo + best.suffix
}
