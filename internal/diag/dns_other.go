//go:build !linux && !windows

package diag

// DNSServers: só o isolamento da rede a usa, e ele não existe neste sistema.
func DNSServers() []string { return nil }
