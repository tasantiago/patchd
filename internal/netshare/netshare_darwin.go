package netshare

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Read confere o que está montado, só até a porta do servidor (netshare_linux.go).
func Read(ctx context.Context) ([]protocol.DiagShare, error) {
	b, err := platform.ExecRunner{Timeout: 10 * time.Second}.Run(ctx, "/sbin/mount")
	if err != nil {
		return nil, err
	}
	return check(ctx, macMounts(string(b)), nil), nil
}
