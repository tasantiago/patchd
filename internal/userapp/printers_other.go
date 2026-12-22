//go:build !windows

package userapp

// SystemPrinters: fora do Windows, a Central não mexe em impressora (no Linux e no Mac, adicionar
// uma fila pede administrador).
func SystemPrinters() Printers { return nil }
