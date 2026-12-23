//go:build !windows

package netshare

import "context"

// ReadOwn: as pastas de rede montadas; no Linux e no macOS, a leitura é a mesma do agente.
func ReadOwn(ctx context.Context) ([]Own, error) {
	list, err := Read(ctx)
	out := make([]Own, len(list))
	for i, s := range list {
		out[i] = Own{DiagShare: s}
	}
	return out, err
}

// Reconnect liga de novo a letra de uma pasta da pessoa.
func Reconnect(string) error { return ErrReconnect }
