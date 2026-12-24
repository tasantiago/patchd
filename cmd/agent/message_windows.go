package main

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

// newMessage: o recado em cada sessão ativa (console e área de trabalho remota), sem esperar o OK.
func newMessage() (show func(ctx context.Context, p jobs.MessageParams) (string, error), can func() bool) {
	return func(_ context.Context, p jobs.MessageParams) (string, error) {
		all, err := platform.Sessions()
		if err != nil {
			return "", err
		}
		n := 0
		var last error
		for id, active := range all {
			if !active {
				continue
			}
			if err := platform.NotifySession(id, messageTitle, messageText(p), 10*time.Minute); err != nil {
				last = err
				continue
			}
			n++
		}
		switch {
		case n > 0:
			return fmt.Sprintf("%d sessão(ões)", n), nil
		case last != nil:
			return "", last
		}
		return "", errors.New("ninguém com a sessão aberta neste computador")
	}, always
}
