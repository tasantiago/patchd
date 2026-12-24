package main

import (
	"context"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/linuxfacts"
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// newLinuxState lê o que só existe num Linux (docs/linux.md): o fim do suporte, a área de trabalho, o domínio e a saúde dos pacotes.
func newLinuxState() func(ctx context.Context) *protocol.LinuxState {
	var health func(ctx context.Context) pkgstate.State
	if manager, _, err := inventory.DetectPackageManager(os.ReadFile); err == nil && manager != "" {
		health = pkgstate.New(platform.ExecRunner{Timeout: 20 * time.Second}, manager).Read
	}
	return linuxfacts.New(health, inventory.PackageDBStamp).State
}
