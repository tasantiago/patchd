//go:build windows

package remoteaccess

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"

	"github.com/tasantiago/patchd/internal/platform"
)

// New: o RustDesk do Windows. dir: a pasta de dados do agente (a janela da senha temporária);
// viaRelay: o agente está fora da rede, falando pelo relé.
func New(dir string, viaRelay func() bool) *RustDesk {
	runner := platform.ExecRunner{Timeout: 30 * time.Second}
	return &RustDesk{Find: findWindows, Dir: dir, ViaRelay: viaRelay, Run: func(ctx context.Context, exe string, args ...string) (string, error) {
		out, err := runner.Run(ctx, exe, args...)
		return string(out), err
	}}
}

// As chaves onde o instalador do RustDesk grava a pasta (o exe e o MSI).
var installKeys = []string{
	`SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\RustDesk`,
	`SOFTWARE\RustDesk\InstallState\RustDesk`,
}

// findWindows acha o rustdesk.exe instalado. Só vale dentro de Program Files: o agente roda o
// executável como SYSTEM, e uma pasta que um usuário comum altera seria escalada de privilégio.
func findWindows() (string, error) {
	dir := ""
	for _, k := range installKeys {
		key, err := registry.OpenKey(registry.LOCAL_MACHINE, k, registry.QUERY_VALUE|registry.WOW64_64KEY)
		if err != nil {
			continue
		}
		v, _, err := key.GetStringValue("InstallLocation")
		_ = key.Close()
		if err == nil && strings.TrimSpace(v) != "" {
			dir = strings.TrimSpace(v)
			break
		}
	}
	if dir == "" {
		dir = filepath.Join(programFiles()[0], "RustDesk")
	}
	exe := filepath.Join(filepath.Clean(dir), "rustdesk.exe")
	fi, err := os.Stat(exe)
	if err != nil || fi.IsDir() {
		return "", nil // não instalado
	}
	if !underProgramFiles(exe) {
		return "", errors.New("o RustDesk está fora de Program Files (" + filepath.Dir(exe) + "): o agente não roda como SYSTEM um programa de uma pasta que usuários podem alterar")
	}
	return exe, nil
}

func programFiles() []string {
	out := []string{}
	for _, v := range []string{"ProgramW6432", "ProgramFiles", "ProgramFiles(x86)"} {
		if p := os.Getenv(v); p != "" {
			out = append(out, filepath.Clean(p))
		}
	}
	return append(out, `C:\Program Files`)
}

func underProgramFiles(exe string) bool {
	e := strings.ToLower(filepath.Clean(exe))
	for _, p := range programFiles() {
		if strings.HasPrefix(e, strings.ToLower(p)+`\`) {
			return true
		}
	}
	return false
}
