package screens

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// Read pergunta ao system_profiler.
func Read(ctx context.Context) (State, error) {
	out, err := platform.ExecRunner{Timeout: 15 * time.Second}.Run(ctx, "/usr/sbin/system_profiler", "SPDisplaysDataType", "-json")
	if err != nil {
		return State{}, err
	}
	return parseProfiler(out)
}

// Set não troca o modo aqui.
func Set(context.Context, string) error { return ErrUnknown }

func upright(string) error { return ErrUnknown }
