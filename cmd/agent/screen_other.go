//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/telaremota"
)

// newScreenRunner: a Tela remota só existe no agente do Windows (docs/tela-remota.md).
func newScreenRunner(context.Context, *slog.Logger, *agent.Client) *telaremota.Runner { return nil }

// runScreenHelper: o auxiliar da Tela remota só existe no Windows.
func runScreenHelper(_ []string, _ io.Reader, _, stderr io.Writer) int {
	fmt.Fprintln(stderr, "patchd-agent: tela-auxiliar só existe no Windows")
	return exitConfig
}
