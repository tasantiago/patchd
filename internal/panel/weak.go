package panel

import (
	"regexp"
	"slices"
	"strings"
)

// commonWords: o que aparece em quase toda lista de senhas vazadas, mais o que é próprio daqui.
var commonWords = []string{
	"administrador", "administrator", "administracao", "administ", "admin", "senha", "password", "passwd", "passw", "pass", "mudar", "mudeme", "trocar", "acesso", "servidor", "server", "patchd", "patch",
	"usuario", "user", "root", "suporte", "sistema", "system", "teste", "test", "master", "login", "bemvindo", "welcome", "letmein", "secret", "segredo",
	"qwertyuiop", "qwerty", "asdfghjkl", "asdfgh", "asdf", "zxcvbnm", "zxcvbn", "qazwsx", "abcdef", "abcd", "abc", "iloveyou", "teamo", "amor",
	"brasil", "flamengo", "corinthians", "palmeiras", "vasco", "futebol", "football", "dragon", "monkey", "shadow", "princess", "sunshine",
	"janeiro", "fevereiro", "marco", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro",
	"verao", "inverno", "outono", "primavera", "summer", "winter", "spring", "segunda", "sexta", "empresa", "institut", "informatica", "local", "default", "padrao",
}

var (
	unleet    = strings.NewReplacer("@", "a", "4", "a", "0", "o", "3", "e", "$", "s", "5", "s", "1", "i", "!", "i", "7", "t")
	plainText = strings.NewReplacer("á", "a", "à", "a", "ã", "a", "â", "a", "é", "e", "ê", "e", "í", "i", "ó", "o", "ô", "o", "õ", "o", "ú", "u", "ç", "c")
	onlyAlpha = regexp.MustCompile(`[^\p{L}]+`)
)

// minOwnLetters: quantas letras ou números têm de sobrar sem as palavras comuns, o nome da conta e as
// sequências.
const minOwnLetters = 6

// WeakPassword diz por que uma senha longa o bastante ainda é fácil de adivinhar ("" se não é): só
// palavras das listas de senhas vazadas, o nome da conta, uma sequência ou poucos símbolos repetidos. A
// OWASP (ASVS 6.2.4) pede essa conferência; o tamanho sozinho aceita "password1234".
func WeakPassword(user, pw string) string {
	s := plainText.Replace(strings.ToLower(pw))
	seen := map[rune]bool{}
	for _, r := range s {
		seen[r] = true
	}
	if len(seen) < 5 {
		return "a senha repete poucos caracteres"
	}
	words := slices.Clone(commonWords)
	for _, p := range strings.FieldsFunc(plainText.Replace(strings.ToLower(user)), func(r rune) bool { return strings.ContainsRune("._-", r) }) {
		if len(p) >= 3 {
			words = append(words, p)
		}
	}
	slices.SortStableFunc(words, func(a, b string) int { return len(b) - len(a) }) // a maior primeiro: "administ" antes de "admin"
	// Sem as sequências ("1234", "9876", "abcd"), como foi digitada e com o "a" no lugar do "@".
	left := func(s string) int {
		for _, w := range words {
			s = strings.ReplaceAll(s, w, " ")
		}
		n, run := 0, 0
		var prev rune
		for i, r := range s {
			if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127) {
				prev, run = 0, 0
				continue
			}
			if d := r - prev; i > 0 && prev != 0 && d >= -1 && d <= 1 {
				if run++; run >= 2 {
					if run == 2 {
						n -= 2 // as duas primeiras da sequência já tinham contado
					}
					prev = r
					continue
				}
			} else {
				run = 0
			}
			n++
			prev = r
		}
		return n
	}
	if min(left(s), left(unleet.Replace(s))) < minOwnLetters {
		return "a senha é feita de palavras comuns, do nome da conta ou de uma sequência"
	}
	if len(onlyAlpha.ReplaceAllString(s, "")) == 0 {
		return "a senha só tem números"
	}
	return ""
}
