package main

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// newRestart: no macOS o patchd não reinicia. O servidor só pede o reinício com o sinal de
// reinício pendente, e o macOS não o expõe (patch.macNoRebootSignal). nil faz o agente
// recusar o job, dizendo por quê.
func newRestart(platform.Runner) func(ctx context.Context, jobID int64, delay time.Duration) error {
	return nil
}

// newAbortRestart: sem reinício pelo patchd, nada a cancelar.
func newAbortRestart(platform.Runner) func(ctx context.Context) error { return nil }

// newShutdown: o desligar do job desligar (desligar_mac.go). O agente só chama sem ninguém
// conectado (who e o dono do /dev/console).
func newShutdown(platform.Runner) func(ctx context.Context, jobID int64) error {
	return macShutdown(startDetached)
}
