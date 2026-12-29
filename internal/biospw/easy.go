package biospw

import (
	"crypto/rand"
	"strings"
)

// A senha fácil de digitar (docs/bios-senha.md, seção 15): a que o técnico põe à mão na tela da BIOS de um computador sem senha. É provisória: a guarda a troca
// pela sorteada (Generate) assim que o computador volta. Quatro sílabas e quatro números, em grupos de quatro: "bafe tuka 2749". São cerca de 33 bits, que ninguém
// tenta à mão numa tela que trava depois de poucos erros.
//
// O tamanho e o alfabeto são os da guarda: o resto do caminho (Check, o agente, a cópia de emergência) não vê diferença.
const (
	easyConsonants = "bcdfghjkmnprstv"
	easyVowels     = "aeu" // sem i e o, que se confundem com 1 e 0
	easyDigits     = "23456789"
)

// easyAvoid: pedaços que virariam palavra imprópria numa tela de trabalho.
var easyAvoid = []string{"cu", "ku", "fud", "fed", "put", "pun", "caga", "kaga", "teta", "meda", "mera", "bura", "nega", "vaca", "vaka"}

// GenerateEasy sorteia uma senha fácil de digitar.
func GenerateEasy() (string, error) {
	for {
		var b strings.Builder
		for range 4 {
			for _, set := range []string{easyConsonants, easyVowels} {
				if err := pick(&b, set); err != nil {
					return "", err
				}
			}
		}
		for range 4 {
			if err := pick(&b, easyDigits); err != nil {
				return "", err
			}
		}
		if pw := b.String(); easyClean(pw) {
			return pw, nil
		}
	}
}

func easyClean(pw string) bool {
	for _, bad := range easyAvoid {
		if strings.Contains(pw, bad) {
			return false
		}
	}
	return true
}

// pick sorteia um símbolo de set, todos com a mesma chance (o resto da divisão favoreceria os primeiros).
func pick(b *strings.Builder, set string) error {
	limit := 256 - 256%len(set)
	var buf [1]byte
	for {
		if _, err := rand.Read(buf[:]); err != nil {
			return err
		}
		if int(buf[0]) < limit {
			b.WriteByte(set[int(buf[0])%len(set)])
			return nil
		}
	}
}
