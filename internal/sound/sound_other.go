//go:build !windows && !linux && !darwin

package sound

import "context"

var settings map[string]string

func read(context.Context) State { return State{} }

func unmute(context.Context, string) error { return ErrUnsupported }

func open(context.Context, string) error { return ErrUnsupported }
