package helpdesk

import (
	"slices"
	"strings"
	"unicode"
)

// Mentions diz se o texto da pessoa cita o que mudou: uma palavra de 4 letras ou mais do nome aparece no
// texto ("o word fecha" cita "Microsoft Word"). As palavras que servem a qualquer programa não contam.
func Mentions(text, name string) bool {
	said := nameWords(text)
	return slices.ContainsFunc(nameWords(name), func(w string) bool {
		return len(w) >= 4 && !slices.Contains(commonNames, w) && !strings.ContainsFunc(w, unicode.IsDigit) && slices.Contains(said, w)
	})
}

func nameWords(s string) []string {
	return strings.FieldsFunc(plain(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
}

// commonNames: palavras de nomes de programas que não dizem de qual se trata.
var commonNames = []string{"microsoft", "windows", "programa", "sistema", "computador", "update", "atualizacao", "versao", "para", "from", "with", "edition", "professional", "standard", "client", "runtime",
	"tools", "driver", "service", "servico", "software", "desktop", "portugues", "brasil", "bits", "redistributable", "mais"}
