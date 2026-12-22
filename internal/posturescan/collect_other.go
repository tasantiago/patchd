//go:build !windows && !linux && !darwin

package posturescan

import (
	"context"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

func collect(context.Context, platform.Runner, *protocol.Posture) []error { return nil }
