//go:build !windows

package platform

// WritableByUsers só existe para o que o agente executa no Windows (o desinstalador do registro).
func WritableByUsers(string) (string, error) { return "", nil }
