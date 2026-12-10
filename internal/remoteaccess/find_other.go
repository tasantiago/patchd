//go:build !windows

package remoteaccess

// New: fora do Windows, o agente não configura o RustDesk (nil).
func New(string, func() bool) *RustDesk { return nil }
