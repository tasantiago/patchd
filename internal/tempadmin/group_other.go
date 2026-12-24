//go:build !windows && !darwin && !linux

package tempadmin

// New: nil, num sistema que o patchd não conhece.
func New(string, func(string, ...any)) *Keeper { return nil }
