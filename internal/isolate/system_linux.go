package isolate

import (
	"bytes"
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

// nft: onde ele está; "" se este computador não o tem.
func nft() string {
	for _, p := range []string{"/usr/sbin/nft", "/sbin/nft"} {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	return ""
}

func newFirewall() firewall {
	return nftFirewall{exists: func() bool { return nft() != "" }, run: func(ctx context.Context, stdin string, args ...string) error {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, nft(), args...) // #nosec G204 -- caminho e argumentos fixos daqui
		cmd.Env = append(os.Environ(), "LC_ALL=C", "LANG=C")
		cmd.Stdin = strings.NewReader(stdin)
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("nft: %w (%s)", err, texto.Clip(strings.Join(strings.Fields(stderr.String()), " "), 300))
		}
		return nil
	}}
}

// refusedHere: a própria máquina recusou a conexão: o reject na saída devolve "sem rota", e o
// drop, "operação não permitida".
func refusedHere(err error) bool {
	return errors.Is(err, syscall.EPERM) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.EHOSTUNREACH)
}

func noRouteHere(err error) bool { return errors.Is(err, syscall.ENETUNREACH) }
