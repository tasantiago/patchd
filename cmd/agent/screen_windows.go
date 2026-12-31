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

// newScreenRunner: a Tela remota do agente do Windows (docs/tela-remota.md). A pergunta vai
// para a tela de quem está logado; com o sim, o auxiliar (este executável, tela-auxiliar)
// abre na sessão dessa pessoa e fala com o agente por stdin e stdout.
func newScreenRunner(ctx context.Context, logger *slog.Logger, client *agent.Client) (run *telaremota.Runner, can func() bool) {
	exe, err := os.Executable()
	if err != nil {
		logger.Warn("tela remota indisponível: caminho do executável", "error", err)
		return nil, nil
	}
	return &telaremota.Runner{
		Ask:  telaremota.AskOnScreen,
		User: telaremota.UserOnScreen,
		Open: func(_ context.Context, p jobs.ScreenParams) (telaremota.Source, error) {
			return telaremota.OpenHelper(exe, telaremota.HelperArgs(p))
		},
		Post:   client.Screen,
		Base:   ctx,
		Logger: logger,
	}, always
}

// runScreenHelper: "patchd-agent.exe tela-auxiliar", aberto pelo agente na sessão do usuário.
func runScreenHelper(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if err := telaremota.RunHelper(args, stdin, stdout); err != nil {
		fmt.Fprintln(stderr, "patchd-agent tela-auxiliar:", err)
		return exitRuntime
	}
	return exitOK
}
