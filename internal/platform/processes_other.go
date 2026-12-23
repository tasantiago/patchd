//go:build !windows

package platform

// Processes: fora do Windows, o agente não precisa (no Mac, quem procura pelo nome é o pgrep: internal/macinstall).
func Processes() ([]Process, error) { return nil, ErrNoProcessList }
