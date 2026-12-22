package diag

import (
	"context"
	"os"

	"github.com/tasantiago/patchd/internal/protocol"
)

// linuxAccount: a conta local, pelo "passwd -S". A do domínio (sssd) ele não conhece.
func linuxAccount(ctx context.Context, c *Collector, account string) (protocol.DiagAccount, error) {
	for _, exe := range []string{"/usr/bin/passwd", "/bin/passwd"} {
		if _, err := os.Stat(exe); err != nil {
			continue
		}
		out, err := c.Run.Run(ctx, exe, "-S", "--", account)
		if err != nil {
			break
		}
		if x, ok := parsePasswdStatus(account, string(out), c.Now()); ok {
			return x, nil
		}
		break
	}
	return protocol.DiagAccount{}, errNotHere
}
