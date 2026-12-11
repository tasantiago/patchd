//go:build !linux && !windows

package vizinhos

import (
	"context"
	"os/exec"
	"time"
)

// readARP: o "arp -an" do macOS (caminho fixo, sem shell, sem DNS).
func readARP(ctx context.Context) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/usr/sbin/arp", "-an").Output()
	if err != nil {
		return nil, err
	}
	return ParseArpA(string(out)), nil
}
