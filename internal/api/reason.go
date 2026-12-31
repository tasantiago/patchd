package api

import (
	"slices"
	"strings"
	"unicode"
)

// O motivo escrito para constar é o que se lê meses depois, numa investigação. Um ponto, "aaaaaaaaaa" ou "teste teste" enchem o campo e não dizem nada.

// fillerWords: o que se escreve para passar pelo campo. Não contam como palavra do motivo; ao lado de outras, não atrapalham.
var fillerWords = []string{"teste", "testando", "test", "motivo", "justificativa", "asdf", "asdfg", "asdfgh", "qwerty", "qwer", "nada", "qualquer", "coisa", "algo", "sei", "sim", "nao", "ok",
	"acesso", "acessar", "remoto", "remota", "tela", "preciso", "precisa", "necessario", "necessidade", "quero", "porque", "urgente", "autorizado", "autorizar", "excecao", "liberar", "liberado", "senha", "ver"}

var joinWord = []string{"de", "da", "do", "das", "dos", "em", "no", "na", "nos", "nas", "um", "uma", "para", "pra", "por", "com", "sem", "que", "ao", "as", "ou"}

// weakReason diz se o texto não explica nada. words: quantas palavras (ou números de chamado) ele precisa ter, sem contar as de ligação e as de enchimento.
func weakReason(s string, words int) bool {
	var said []string
	for _, w := range strings.FieldsFunc(foldText(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }) {
		if len(w) < 2 || slices.Contains(fillerWords, w) || slices.Contains(joinWord, w) || slices.Contains(said, w) || mashed(w) {
			continue
		}
		said = append(said, w)
	}
	return len(said) < words
}

// mashed: teclas batidas: uma letra só ("aaaa"), um pedaço repetido ("dasdas") ou uma palavra comprida sem vogal ("dfghj"). Número de três algarismos ou mais é um chamado.
func mashed(w string) bool {
	if strings.IndexFunc(w, func(r rune) bool { return !unicode.IsDigit(r) }) < 0 {
		return len(w) < 3 || strings.Count(w, w[:1]) == len(w)
	}
	for n := 1; n <= len(w)/2; n++ {
		if len(w)%n == 0 && (n > 1 || len(w) > 2) && strings.Repeat(w[:n], len(w)/n) == w {
			return true
		}
	}
	return len(w) > 4 && !strings.ContainsAny(w, "aeiouy0123456789")
}

const weakReasonText = "O motivo não explica nada. Escreva o que vai ser feito e onde, ou o número do chamado: é o que se lê depois, numa investigação."
