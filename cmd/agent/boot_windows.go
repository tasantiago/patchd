package main

import (
	"context"
	"fmt"
	"time"

	"github.com/tasantiago/patchd/internal/bioswrite"
	"github.com/tasantiago/patchd/internal/platform"
)

func systemBitLocker() bioswrite.BitLocker { return bioswrite.WindowsBitLocker{} }

// newRestartWhy marca o reinício com o motivo que a pessoa lê. Se já há um marcado, de outro programa, este toma o lugar: quem pediu está na frente do
// computador.
func newRestartWhy(run platform.Runner) whyFunc {
	return func(ctx context.Context, jobID int64, delay time.Duration, why string) error {
		msg := fmt.Sprintf("patchd (job %d): este computador vai reiniciar em %d minuto(s) %s. Salve seu trabalho.", jobID, int(delay/time.Minute), why)
		mark := func() error {
			_, err := run.Run(ctx, shutdownExe(), "/r", "/t", fmt.Sprint(int(delay/time.Second)), "/d", "p:2:4", "/c", msg)
			return err
		}
		err := mark()
		if shutdownCode(err) == shutdownAlready {
			_, _ = run.Run(ctx, shutdownExe(), "/a")
			err = mark()
		}
		return err
	}
}
