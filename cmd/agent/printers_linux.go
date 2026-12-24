package main

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/cups"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// newAddPrinter põe no computador uma impressora da lista da TI (docs/impressoras.md). Quem grava é o serviço de impressão, a pedido do agente.
func newAddPrinter() func(ctx context.Context, p protocol.SelfServicePrinter) error {
	c := &cups.CUPS{Run: platform.ExecRunner{Timeout: time.Minute}}
	return func(ctx context.Context, p protocol.SelfServicePrinter) error {
		_, err := c.Add(ctx, p)
		return err
	}
}
