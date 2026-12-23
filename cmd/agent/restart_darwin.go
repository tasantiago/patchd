package main

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// newRestart: nil, porque o macOS não expõe o reinício pendente (patch.macNoRebootSignal), e o job que depende
// dele, o das campanhas, é recusado. O reinício que a TI pede é outro caminho (macrestart_darwin.go).
func newRestart(platform.Runner) func(ctx context.Context, jobID int64, delay time.Duration) error {
	return nil
}

// newAbortRestart: nil; quem cancela o reinício pedido é o próprio macrestart.
func newAbortRestart(platform.Runner) func(ctx context.Context) error { return nil }

// newShutdown: o desligar do job desligar (desligar_mac.go). O agente só chama sem ninguém
// conectado (who e o dono do /dev/console).
func newShutdown(platform.Runner) func(ctx context.Context, jobID int64) error {
	return macShutdown(startDetached)
}
