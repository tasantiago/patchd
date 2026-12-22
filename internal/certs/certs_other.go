//go:build !windows

package certs

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Read só existe no Windows.
func Read(context.Context, time.Time) ([]protocol.DiagCert, error) { return nil, ErrUnsupported }
