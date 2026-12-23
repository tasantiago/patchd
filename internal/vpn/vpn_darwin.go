package vpn

import (
	"context"

	"github.com/tasantiago/patchd/internal/platform"
)

// Read lê as VPNs das configurações do sistema. O servidor delas não aparece.
func Read(ctx context.Context) ([]VPN, error) {
	out, err := platform.ExecRunner{Timeout: readTimeout}.Run(ctx, "/usr/sbin/scutil", "--nc", "list")
	return tidy(parseScutil(string(out))), err
}
