package vpn

import (
	"context"
	"os/exec"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
)

// Read lê as VPNs do NetworkManager.
func Read(ctx context.Context) ([]VPN, error) {
	nmcli, err := exec.LookPath("nmcli")
	if err != nil {
		return nil, ErrUnknown
	}
	run := platform.ExecRunner{Timeout: readTimeout}
	out, err := run.Run(ctx, nmcli, "-t", "-f", "UUID,TYPE,STATE,NAME", "connection", "show")
	if err != nil {
		return nil, err
	}
	var l []VPN
	for _, v := range parseNmcli(string(out)) {
		if v.kind == "vpn" {
			get := func(field string) string {
				b, _ := run.Run(ctx, nmcli, "-e", "no", "-g", field, "connection", "show", v.uuid)
				return strings.TrimSpace(string(b))
			}
			v.Servers = nmServers(get("vpn.service-type"), get("vpn.data"))
		}
		l = append(l, v.VPN)
	}
	return tidy(l), nil
}
