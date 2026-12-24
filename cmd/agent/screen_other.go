//go:build !windows && !linux

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/telaremota"
)

// newScreenRunner: a Tela remota só existe nos agentes do Windows e do Linux (docs/tela-remota.md).
func newScreenRunner(context.Context, *slog.Logger, *agent.Client) (*telaremota.Runner, func() bool) {
	return nil, nil
}

// runScreenHelper: idem.
func runScreenHelper(_ []string, _ io.Reader, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "patchd-agent: tela-auxiliar só existe no Windows e no Linux")
	return exitConfig
}
