package posturescan

import (
	"context"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

const macLogin = "/Library/Preferences/com.apple.loginwindow"

// collectMac: só comandos do macOS, por caminho absoluto. Não depende do sistema em que
// compila, para ser testado em qualquer um.
func collectMac(ctx context.Context, run platform.Runner, p *protocol.Posture) []error {
	return steps(map[string]func() error{
		"FileVault": func() error {
			out, err := run.Run(ctx, "/usr/bin/fdesetup", "status")
			enc := onOff(string(out), "FileVault is On", "FileVault is Off")
			if enc == nil {
				return err
			}
			v := protocol.PostureVolume{Mount: "/", System: true, Encrypted: enc}
			if *enc {
				v.Detail = "FileVault"
			}
			p.Volumes = []protocol.PostureVolume{v}
			return nil
		},
		"firewall": func() error {
			out, err := run.Run(ctx, "/usr/libexec/ApplicationFirewall/socketfilterfw", "--getglobalstate")
			if err != nil {
				return err
			}
			p.Firewall = &protocol.PostureFirewall{Name: "Firewall do macOS", Enabled: macFirewall(string(out))}
			return nil
		},
		"integridade do sistema": func() error {
			out, err := run.Run(ctx, "/usr/bin/csrutil", "status")
			p.SIP = onOff(string(out), "enabled", "disabled")
			return err
		},
		"Gatekeeper": func() error {
			out, err := run.Run(ctx, "/usr/sbin/spctl", "--status") // sai com código quando desligado
			if p.Gatekeeper = onOff(string(out), "assessments enabled", "assessments disabled"); p.Gatekeeper != nil {
				return nil
			}
			return err
		},
		"administradores": func() error {
			out, err := run.Run(ctx, "/usr/bin/dscl", ".", "-read", "/Groups/admin", "GroupMembership")
			if err != nil {
				return err
			}
			p.Admins, p.AdminsKnown = macAdmins(string(out)), true
			return nil
		},
		"tela de login": func() error {
			// O defaults sai com erro quando a chave não existe: é o normal.
			out, err := run.Run(ctx, "/usr/bin/defaults", "read", macLogin, "autoLoginUser")
			p.AutoLogon = ptr(err == nil && strings.TrimSpace(string(out)) != "")
			out, err = run.Run(ctx, "/usr/bin/defaults", "read", macLogin, "GuestEnabled")
			p.Guest = ptr(err == nil && strings.TrimSpace(string(out)) == "1")
			return nil
		},
		"ssh": func() error {
			_, err := run.Run(ctx, "/bin/launchctl", "print", "system/com.openssh.sshd") // só existe com o Login Remoto ligado
			p.SSH = ptr(err == nil)
			return nil
		},
	})
}
