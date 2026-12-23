// Package diskkey guarda a chave de recuperação do disco de um Mac (docs/filevault.md): a que abre o FileVault quando ninguém
// sabe a senha. A guarda é a mesma da senha da BIOS (a chave do servidor), com outro propósito: um envelope de uma não abre como
// o da outra. A chave já sai do Mac fechada para a guarda.
package diskkey

import (
	"errors"
	"regexp"
	"strings"

	"github.com/tasantiago/patchd/internal/machinebox"
)

const (
	// PurposeEscrow: do Mac para a guarda.
	PurposeEscrow = "filevault-guarda"
	// PurposeMachine: da guarda para o próprio Mac, num job (conferir ou trocar a chave).
	PurposeMachine = "filevault"
)

var (
	// ErrFormat: não é uma chave de recuperação da Apple.
	ErrFormat = errors.New("a chave não tem o formato da chave de recuperação do FileVault")
	// ErrOtherMachine: o envelope é de outro computador (alguém trocou envelopes no banco).
	ErrOtherMachine = errors.New("o envelope da guarda é de outro computador")

	pattern = regexp.MustCompile(`^(?:[A-Z0-9]{4}-){5}[A-Z0-9]{4}$`)
)

// Check confere o formato: seis grupos de quatro, como a Apple mostra.
func Check(key string) error {
	if !pattern.MatchString(key) {
		return ErrFormat
	}
	return nil
}

// Seal fecha a chave para a guarda, com o ID do computador dentro.
func Seal(escrowPub []byte, machineID, key string) ([]byte, error) {
	if err := Check(key); err != nil {
		return nil, err
	}
	if machineID == "" || strings.ContainsAny(machineID, "\n\x00") {
		return nil, errors.New("ID de máquina inválido")
	}
	return machinebox.Seal(escrowPub, PurposeEscrow, []byte(machineID+"\n"+key))
}

// Open abre o envelope da guarda e confere o computador e o formato.
func Open(escrowPriv []byte, machineID string, sealed []byte) (string, error) {
	pt, err := machinebox.Open(escrowPriv, PurposeEscrow, sealed)
	if err != nil {
		return "", err
	}
	id, key, ok := strings.Cut(string(pt), "\n")
	switch {
	case !ok:
		return "", ErrFormat
	case id != machineID:
		return "", ErrOtherMachine
	}
	return key, Check(key)
}
