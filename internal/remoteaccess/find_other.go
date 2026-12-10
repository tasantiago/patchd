//go:build !windows

package remoteaccess

// New: fora do Windows, o agente não configura o RustDesk (nil).
func New() *RustDesk { return nil }
