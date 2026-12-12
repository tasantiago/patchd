package vizinhos

import (
	"context"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
)

// readARP: o "arp -a" do próprio Windows. A pasta do sistema vem do Windows
// (GetSystemDirectory), não de variável de ambiente; sem shell, argumento fixo.
func readARP(ctx context.Context) ([]Entry, error) {
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, filepath.Join(sys, "arp.exe"), "-a").Output() // #nosec G204 G702 -- executável do sistema, pasta vinda do Windows, argumento fixo
	if err != nil {
		return nil, err
	}
	return ParseArpA(string(out)), nil
}
