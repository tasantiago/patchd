//go:build !windows

package remoteaccess

// New: fora do Windows, o agente nunca configurou o RustDesk (nil).
func New(string) *Leftover { return nil }
