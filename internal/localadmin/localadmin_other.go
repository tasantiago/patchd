//go:build !windows

package localadmin

import "errors"

// Supported: no Linux e no macOS não há a conta de administrador de fábrica com senha compartilhada: o root
// do macOS e o do Ubuntu nascem sem senha.
const Supported = false

// Refusal: este sistema não troca.
func Refusal() string { return "só o Windows tem a conta de administrador de fábrica" }

// Set não existe aqui.
func Set(string) (string, bool, error) { return "", false, errors.New(Refusal()) }
