//go:build !windows && !linux

package lostfile

import (
	"context"
	"os/exec"
	"runtime"
)

// O macOS pergunta à pessoa antes de deixar um programa ver a mesa, os documentos e a Lixeira: a Central não olha, e
// ensina o caminho do próprio sistema.
func here() place {
	return place{remote: func(string) bool { return false }, away: func(string, error) bool { return false }, same: func(a, b string) bool { return a == b }}
}

// Show abre a pasta com o arquivo marcado.
func Show(ctx context.Context, path string) error {
	if runtime.GOOS != "darwin" {
		return ErrUnsupported
	}
	return exec.CommandContext(ctx, "/usr/bin/open", "-R", path).Run() // #nosec G204 -- o programa do sistema
}

// ShowTrash não abre a Lixeira aqui.
func ShowTrash(context.Context) error { return ErrUnsupported }
