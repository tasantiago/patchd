package main

import (
	"context"
	"fmt"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

// macShutdown agenda o desligar do job desligar (Aula 22.3) no macOS, em jobs.ShutdownDelay,
// pelo /sbin/shutdown (que segue sozinho, numa sessão própria, até a hora). Fora do
// restart_darwin.go para o teste rodar em qualquer sistema.
func macShutdown(run platform.Runner) func(ctx context.Context, jobID int64) error {
	return func(ctx context.Context, jobID int64) error {
		msg := fmt.Sprintf("patchd (job %d): desligando a máquina que o patchd ligou pela rede para atualizar.", jobID)
		_, err := run.Run(ctx, "/sbin/shutdown", "-h", fmt.Sprintf("+%d", int(jobs.ShutdownDelay/time.Minute)), msg)
		return err
	}
}
