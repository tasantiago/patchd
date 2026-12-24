package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/telaremota"
)

// newScreenRunner: a Tela remota do agente do Linux (docs/tela-remota.md). A pergunta vai para a sessão gráfica (o zenity); com o sim, o
// auxiliar (este executável, tela-auxiliar) abre nela, como a pessoa, e fala com o agente por stdin e stdout.
func newScreenRunner(ctx context.Context, logger *slog.Logger, client *agent.Client) *telaremota.Runner {
	if !telaremota.CanAsk() {
		logger.Info("tela remota indisponível: a máquina não tem como perguntar na tela (instale o zenity)")
		return nil
	}
	exe, err := os.Executable()
	if err != nil {
		logger.Warn("tela remota indisponível: caminho do executável", "error", err)
		return nil
	}
	return &telaremota.Runner{
		Ask: telaremota.AskOnScreen,
		Open: func(_ context.Context, p jobs.ScreenParams) (telaremota.Source, error) {
			return telaremota.OpenHelper(exe, telaremota.HelperArgs(p), p.Until)
		},
		Post:   client.Screen,
		Base:   ctx,
		Logger: logger,
	}
}

// runScreenHelper: "patchd-agent tela-auxiliar", aberto pelo agente na sessão da pessoa.
func runScreenHelper(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := telaremota.RunHelper(args, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, err)
		return exitRuntime
	}
	return exitOK
}
