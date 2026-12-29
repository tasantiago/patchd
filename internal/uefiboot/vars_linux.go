package uefiboot

import "os"

// System são as variáveis desta placa.
func System() (Vars, error) {
	if _, err := os.Stat(EfivarsDir); err != nil {
		return nil, err
	}
	return Efivars{Dir: EfivarsDir}, nil
}
