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
	run := platform.ExecRunner{}
	return &macrestart.Restarter{Run: run, Mac: macsession.Mac{Run: run, Users: hoststate.LoggedUsers}, Start: startDetached, Tell: macTell(),
		Now: time.Now, Sleep: macrestart.Sleep, Log: logger.Warn}
}

// macTell mostra um recado na tela, sem esperar que o fechem.
func macTell() func(ctx context.Context, title, text string) (string, error) {
	screen := askscreen.New()
	screen.Run = platform.ExecRunner{Timeout: askscreen.TellFor + time.Minute} // a janela fica até fecharem
	return screen.Tell
}
