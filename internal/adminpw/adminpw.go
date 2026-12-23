// Package adminpw sorteia a senha do administrador local de cada computador e a fecha para a guarda
// (docs/admin-local.md). A guarda é a mesma da senha da BIOS (a chave do servidor), com outro propósito:
// um envelope de uma não abre como o da outra.
package adminpw

import (
	"crypto/rand"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/machinebox"
)

const (
	// PurposeEscrow: o envelope da guarda. PurposeMachine: o que vai ao computador, no job.
	PurposeEscrow  = "admin-local-guarda"
	PurposeMachine = "admin-local"
	// PurposeShared: o da senha que a conta de suporte tem hoje em todos os Macs.
	PurposeShared = "admin-local-de-hoje"

	lower   = "abcdefghjkmnpqrstuvwxyz" // sem i, l, o
	upper   = "ABCDEFGHJKMNPQRSTUVWXYZ" // sem I, L, O
	digits  = "23456789"                // sem 0, 1
	symbols = lower + upper + digits
	letters = 16
	// Length: quatro grupos de quatro, com hífens: abCD-2efg-HJ3k-mnpq. Cerca de 92 bits, e serve às
	// políticas de complexidade (maiúscula, minúscula, número, símbolo) e de 14 caracteres.
	Length = letters + 3
)

// Generate sorteia uma senha com pelo menos uma maiúscula, uma minúscula e um número. Sorteia de novo
// a senha inteira se faltar: forçar uma posição deixaria um padrão.
func Generate() string {
	for {
		var b strings.Builder
		for i := range letters {
			if i > 0 && i%4 == 0 {
				b.WriteByte('-')
			}
			b.WriteByte(symbols[pick(len(symbols))])
		}
		if s := b.String(); Check(s) == nil {
			return s
		}
	}
}

// pick sorteia um índice sem viés: o byte que sobra da divisão exata é descartado.
func pick(n int) int {
	limit := 256 - 256%n
	var b [1]byte
	for {
		_, _ = rand.Read(b[:]) // nunca falha (crypto/rand, Go 1.24+)
		if int(b[0]) < limit {
			return int(b[0]) % n
		}
	}
}

// ErrFormat: não é uma senha deste pacote.
var ErrFormat = errors.New("a senha não tem o formato da guarda")

// Check confere o formato. O agente recusa outra coisa: o job não serve para pôr uma senha escolhida
// por alguém.
func Check(s string) error {
	if len(s) != Length || !strings.ContainsAny(s, lower) || !strings.ContainsAny(s, upper) || !strings.ContainsAny(s, digits) {
		return ErrFormat
	}
	for i := range len(s) {
		if (i%5 == 4) != (s[i] == '-') || s[i] != '-' && !strings.Contains(symbols, string(s[i])) {
			return ErrFormat
		}
	}
	return nil
}

// MaxOld: o tamanho da senha que uma pessoa escolheu, em letras.
const MaxOld = 128

// ErrOld: não serve como a senha de hoje.
var ErrOld = errors.New("a senha de hoje precisa ter de 1 a 128 letras, sem quebra de linha")

// CheckOld confere a senha que a conta tem hoje, escolhida por uma pessoa: serve só para trocá-la, nunca para pô-la.
func CheckOld(s string) error {
	if n := utf8.RuneCountInString(s); n < 1 || n > MaxOld || !utf8.ValidString(s) || strings.ContainsFunc(s, unicode.IsControl) {
		return ErrOld
	}
	return nil
}

// SealShared fecha para a guarda a senha que a conta tem hoje em todos os Macs, com o nome da conta dentro.
func SealShared(escrowPub []byte, account, pw string) ([]byte, error) {
	if err := CheckOld(pw); err != nil {
		return nil, err
	}
	if account == "" || strings.ContainsAny(account, "\n\x00") {
		return nil, errors.New("conta inválida")
	}
	return machinebox.Seal(escrowPub, PurposeShared, []byte(account+"\n"+pw))
}

// OpenShared abre o envelope e confere a conta.
func OpenShared(escrowPriv []byte, account string, sealed []byte) (string, error) {
	pt, err := machinebox.Open(escrowPriv, PurposeShared, sealed)
	if err != nil {
		return "", err
	}
	name, pw, ok := strings.Cut(string(pt), "\n")
	if !ok || name != account {
		return "", errors.New("o envelope é da senha de outra conta")
	}
	return pw, CheckOld(pw)
}

// ErrOtherMachine: o envelope é de outro computador (alguém trocou envelopes no banco).
var ErrOtherMachine = errors.New("o envelope da guarda é de outro computador")

// Seal fecha a senha para a guarda, com o ID do computador dentro.
func Seal(escrowPub []byte, machineID, pw string) ([]byte, error) {
	if err := Check(pw); err != nil {
		return nil, err
	}
	if machineID == "" || strings.ContainsAny(machineID, "\n\x00") {
		return nil, errors.New("ID de máquina inválido")
	}
	return machinebox.Seal(escrowPub, PurposeEscrow, []byte(machineID+"\n"+pw))
}

// Open abre o envelope da guarda e confere o computador e o formato.
func Open(escrowPriv []byte, machineID string, sealed []byte) (string, error) {
	pt, err := machinebox.Open(escrowPriv, PurposeEscrow, sealed)
	if err != nil {
		return "", err
	}
	id, pw, ok := strings.Cut(string(pt), "\n")
	switch {
	case !ok:
		return "", ErrFormat
	case id != machineID:
		return "", ErrOtherMachine
	}
	return pw, Check(pw)
}
