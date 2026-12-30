//go:build !linux

package localadmin

// NewWatch: só no Linux a conta de suporte é conferida.
func NewWatch(string, func(string, ...any)) *Watch { return nil }
