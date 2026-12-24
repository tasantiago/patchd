//go:build !linux

package main

import (
	"context"

	"github.com/tasantiago/patchd/internal/protocol"
)

// newAddPrinter: no Windows, a própria Central adiciona, na conta da pessoa.
func newAddPrinter() func(ctx context.Context, p protocol.SelfServicePrinter) error { return nil }
