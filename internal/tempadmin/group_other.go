//go:build !windows

package tempadmin

// New: nil, porque só o Windows tem este grupo.
func New(string, func(string, ...any)) *Keeper { return nil }
