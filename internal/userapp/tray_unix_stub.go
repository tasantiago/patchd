//go:build !windows

package userapp

import (
	"context"
	"errors"
)

// RunTray: o ícone fora do Windows (tray_linux.go, tray_darwin.go). Sem lugar para ele
// (ErrNoTray), a Central segue sem ícone (RunHeadless), com os avisos nas notificações.
func RunTray(ctx context.Context, opts TrayOptions) error {
	if err := runTray(ctx, opts); !errors.Is(err, ErrNoTray) {
		return err
	}
	return RunHeadless(ctx, opts)
}
