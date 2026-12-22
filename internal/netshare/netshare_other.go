//go:build !windows && !linux && !darwin

package netshare

import (
	"context"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Read: sistema sem a leitura.
func Read(context.Context) ([]protocol.DiagShare, error) { return nil, nil }
