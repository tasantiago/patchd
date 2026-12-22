package userapp

import (
	"errors"
	"testing"

	"golang.org/x/sys/windows"
)

// No Windows do CI: a leitura funciona, e uma fila que não existe volta com erro, sem abrir janela.
func TestImpressorasDoWindows(t *testing.T) {
	p := SystemPrinters()
	names, standard, err := p.Installed()
	t.Logf("impressoras: %q, padrão %q, %v", names, standard, err)
	for _, n := range names {
		if n == "" {
			t.Error("impressora sem nome: a estrutura foi lida errado")
		}
	}
	if err := p.Add(`\\127.0.0.1\patchd-nao-existe`); err == nil {
		t.Error("adicionou uma fila que não existe")
	} else {
		t.Logf("fila inexistente: %v", err)
	}
	if err := p.SetDefault(`\\127.0.0.1\patchd-nao-existe`); err == nil {
		t.Error("virou padrão uma impressora que não existe")
	}
	for e, quer := range map[error]error{windows.ERROR_PRINTER_DRIVER_DOWNLOAD_NEEDED: ErrPrinterDriver, windows.ERROR_ACCESS_DENIED: ErrPrinterAccess, windows.ERROR_BAD_NETPATH: ErrPrinterServer} {
		if g := printerError(e); !errors.Is(g, quer) {
			t.Errorf("%v: %v", e, g)
		}
	}
}
