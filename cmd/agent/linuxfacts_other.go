//go:build !linux

package main

import (
	"context"

	"github.com/tasantiago/patchd/internal/protocol"
)

func newLinuxState() func(ctx context.Context) *protocol.LinuxState {
	return func(context.Context) *protocol.LinuxState { return nil }
}
