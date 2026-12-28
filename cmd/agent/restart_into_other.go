//go:build !linux && !windows

package main

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// newRestartInto: só o Windows e o Linux sabem parar na tela da BIOS.
func newRestartInto(context.Context, platform.Runner) (into func(ctx context.Context, jobID int64, delay time.Duration, screen string) error, stayOut func(ctx context.Context, screen string) error) {
	return nil, nil
}
