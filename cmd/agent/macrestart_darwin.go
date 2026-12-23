package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/macrestart"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
)

// newMacRestart: o reinício que a TI pede num Mac (docs/macos.md).
func newMacRestart(logger *slog.Logger) *macrestart.Restarter {
	screen := askscreen.New()
	screen.Run = platform.ExecRunner{Timeout: askscreen.TellFor + time.Minute} // a janela fica até fecharem
	run := platform.ExecRunner{}
	return &macrestart.Restarter{Run: run, Mac: macsession.Mac{Run: run, Users: hoststate.LoggedUsers}, Start: startDetached,
		Tell: func(ctx context.Context, title, text string) (string, error) { return screen.Tell(ctx, title, text) },
		Now:  time.Now, Sleep: macrestart.Sleep, Log: logger.Warn}
}
