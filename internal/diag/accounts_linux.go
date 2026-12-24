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
			x.Locked = x.Locked || faillocked(ctx, c, account)
			return x, nil
		}
		break
	}
	return protocol.DiagAccount{}, errNotHere
}

// faillocked: a conta está travada por senha errada neste computador (pam_faillock).
func faillocked(ctx context.Context, c *Collector, account string) bool {
	tool := first("/usr/sbin/faillock", "/sbin/faillock", "/usr/bin/faillock")
	if tool == "" || first("/run/faillock") == "" {
		return false
	}
	out, err := c.Run.Run(ctx, tool, "--user", account)
	if err != nil {
		return false
	}
	conf := readText("/etc/security/faillock.conf")
	for _, p := range []string{"/etc/pam.d/system-auth", "/etc/pam.d/password-auth", "/etc/pam.d/common-auth"} {
		conf += "\n" + pamFaillock(readText(p))
	}
	return faillockCounts(string(out), conf, c.Now())
}
