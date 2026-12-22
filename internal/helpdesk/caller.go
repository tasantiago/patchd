package helpdesk

import "strings"

// Matches diz se a pessoa é a que ligou: todas as palavras da busca aparecem no nome ou na conta, em
// qualquer ordem, sem diferença de maiúscula nem de acento ("maria conc" acha Maria da Conceição).
func Matches(search string, texts ...string) bool {
	words := strings.Fields(plain(search))
	all := plain(strings.Join(texts, " "))
	for _, w := range words {
		if !strings.Contains(all, w) {
			return false
		}
	}
	return len(words) > 0
}
