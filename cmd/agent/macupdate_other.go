//go:build !darwin

package main

import (
	"log/slog"

	"github.com/tasantiago/patchd/internal/macupdate"
)

// newMacUpdate: nil, porque só o macOS tem a lista de atualizações da Apple.
func newMacUpdate(string, []byte, *slog.Logger) *macupdate.Keeper { return nil }
