//go:build !windows

package deskapps

import "context"

// Open: só no Windows o sistema diz qual janela parou de responder.
func Open() ([]App, error) { return nil, ErrUnsupported }

// Close: só no Windows.
func Close(context.Context, string) error { return ErrUnsupported }

// Kill: só no Windows.
func Kill(context.Context, string) error { return ErrUnsupported }
