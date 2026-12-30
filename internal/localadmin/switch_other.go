//go:build !windows

package localadmin

// NewSwitch: só o Windows tem a conta de fábrica desligada.
func NewSwitch(string, func(string, ...any)) *Switch { return nil }
