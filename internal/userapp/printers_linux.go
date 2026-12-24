package userapp

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/cups"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// As impressoras do Linux (internal/cups): a Central lê as filas e troca a padrão, na conta da pessoa; quem adiciona é o agente.

type linuxPrinters struct{ cups *cups.CUPS }

// SystemPrinters: as do serviço de impressão do Linux.
func SystemPrinters() Printers {
	return linuxPrinters{&cups.CUPS{Run: platform.ExecRunner{Timeout: printerReadTime}}}
}

// PrintersByAgent: no Linux, pôr uma impressora no computador pede administrador.
const PrintersByAgent = true

const printerReadTime = 10 * time.Second

// Installed diz os endereços: é o que a lista da TI tem.
func (l linuxPrinters) Installed() (uris []string, standard string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), printerReadTime)
	defer cancel()
	list, def, err := l.cups.Queues(ctx)
	for _, q := range list {
		uris = append(uris, q.URI)
		if strings.EqualFold(q.Name, def) {
			standard = q.URI
		}
	}
	return uris, standard, err
}

func (linuxPrinters) Add(string) error { return errors.New("quem adiciona é o agente") }

func (l linuxPrinters) SetDefault(path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), printerReadTime)
	defer cancel()
	return l.cups.SetDefault(ctx, protocol.PrinterPath(path))
}
