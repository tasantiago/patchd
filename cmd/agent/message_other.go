//go:build !windows

package main

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

// newMessage: o recado pelo zenity, pelo kdialog ou por uma notificação (Linux), ou pelo osascript (macOS). can: a máquina tem como, agora.
func newMessage() (show func(ctx context.Context, p jobs.MessageParams) (string, error), can func() bool) {
	a := askscreen.New()
	a.Run = platform.ExecRunner{Timeout: askscreen.TellFor + time.Minute} // a janela fica até fecharem
	return func(ctx context.Context, p jobs.MessageParams) (string, error) {
		return a.Tell(ctx, messageTitle, messageText(p))
	}, a.CanTell
}
