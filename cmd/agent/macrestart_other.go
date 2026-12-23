//go:build !darwin

package main

import (
	"log/slog"

	"github.com/tasantiago/patchd/internal/macrestart"
)

// newMacRestart: nil, porque nos outros sistemas o reinício pendente tem sinal (newRestart).
func newMacRestart(*slog.Logger) *macrestart.Restarter { return nil }
