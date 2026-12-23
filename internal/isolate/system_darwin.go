package isolate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/texto"
)

const pfctlPath = "/sbin/pfctl"

func newFirewall() firewall { return pfFirewall{run: pfctl} }

func pfctl(ctx context.Context, stdin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, pfctlPath, args...) // #nosec G204 -- caminho fixo e argumentos daqui
	cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("pfctl: %w (%s)", err, texto.Clip(strings.Join(strings.Fields(string(out)), " "), 300))
	}
	return string(out), nil
}

// refusedHere: não é usada no macOS, em que a conexão barrada espera (pfFirewall.Proven).
func refusedHere(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES)
}

func noRouteHere(err error) bool { return errors.Is(err, syscall.ENETUNREACH) }
