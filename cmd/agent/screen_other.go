package main

import (
	"context"
	"log/slog"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/telaremota"
)

// newScreenRunner: a Tela remota só existe no agente do Windows (docs/tela-remota.md).
func newScreenRunner(context.Context, *slog.Logger, *agent.Client) *telaremota.Runner { return nil }
