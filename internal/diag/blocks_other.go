//go:build !windows && !linux && !darwin

package diag

import (
	"context"
	"time"
)

var systemBlocks []block

func cpuCount() int                                 { return 1 }
func uptime() (time.Duration, error)                { return 0, errNotHere }
func readProcesses(context.Context) ([]proc, error) { return nil, errNotHere }
