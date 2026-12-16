//go:build !windows

package main

import (
	"context"

	"github.com/tasantiago/patchd/internal/jobs"
)

// newTerminalAsk: fora do Windows, ainda não há como perguntar na tela de quem está logado;
// o agente não anuncia terminal-pergunta-v1 e recusa o job.
func newTerminalAsk() func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error) {
	return nil
}
