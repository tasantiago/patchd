package posturescan

import (
	"context"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

func collect(ctx context.Context, run platform.Runner, p *protocol.Posture) []error {
	return collectMac(ctx, run, p)
}
