//go:build !windows && !linux

package userapp

// SystemPrinters: no Mac, a Central não mexe em impressora (adicionar uma fila pede administrador).
func SystemPrinters() Printers { return nil }

// PrintersByAgent: só no Linux.
const PrintersByAgent = false
