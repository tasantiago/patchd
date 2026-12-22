package netshare

import (
	"context"
	"os"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Read confere o que está montado, só até a porta do servidor: abrir uma montagem de um servidor caído
// prende o processo.
func Read(ctx context.Context) ([]protocol.DiagShare, error) {
	b, err := os.ReadFile("/proc/self/mounts")
	if err != nil {
		return nil, err
	}
	return check(ctx, linuxMounts(string(b)), nil), nil
}
