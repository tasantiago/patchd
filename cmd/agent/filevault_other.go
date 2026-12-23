//go:build !darwin

package main

import (
	"log/slog"

	"github.com/tasantiago/patchd/internal/filevault"
)

// newFileVault: nil, porque o FileVault só existe no Mac.
func newFileVault(string, string, []byte, *slog.Logger) *filevault.Keeper { return nil }
