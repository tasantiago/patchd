//go:build !windows

package diag

import (
	"context"

	"github.com/tasantiago/patchd/internal/protocol"
)

// lpstatBlock: a impressão pelo CUPS (Linux e macOS). O lpstat sai com erro quando não há
// impressora ou o serviço está parado: vale o texto.
func lpstatBlock(ctx context.Context, c *Collector, lpstat string) (func(*protocol.Diagnosis), error) {
	if lpstat == "" {
		return nil, errNotHere
	}
	out, err := c.Run.Run(ctx, lpstat, "-r", "-d", "-p", "-o")
	if len(out) == 0 && err != nil {
		return nil, err
	}
	p := parseLpstat(string(out), c.Now())
	return func(d *protocol.Diagnosis) { d.Printing = p }, nil
}
