//go:build !windows && !linux && !darwin

package ease

import "context"

func pages() map[string]string { return nil }

func read(context.Context) State         { return State{} }
func off(context.Context, string) error  { return ErrUnsupported }
func use(context.Context, string) error  { return ErrUnsupported }
func open(context.Context, string) error { return ErrUnsupported }
