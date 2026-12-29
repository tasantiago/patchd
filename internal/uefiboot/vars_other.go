//go:build !windows && !linux

package uefiboot

import "errors"

// System: só o Windows e o Linux.
func System() (Vars, error) {
	return nil, errors.New("este sistema não mostra a inicialização da placa")
}
