package posturescan

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

func collect(ctx context.Context, run platform.Runner, p *protocol.Posture) []error {
	return collectLinux(ctx, run, "/", p)
}

// collectLinux lê a partir de root (nos testes, uma pasta com os arquivos de mentira).
func collectLinux(ctx context.Context, run platform.Runner, root string, p *protocol.Posture) []error {
	read := func(path string) string {
		b, err := os.ReadFile(filepath.Join(root, path)) // #nosec G304 -- caminhos fixos do sistema
		if err != nil {
			return ""
		}
		return string(b)
	}
	exists := func(path string) bool { _, err := os.Stat(filepath.Join(root, path)); return err == nil }
	active := func(unit string) bool {
		for _, ctl := range []string{"/usr/bin/systemctl", "/bin/systemctl"} {
			if exists(ctl) {
				out, _ := run.Run(ctx, ctl, "is-active", unit)
				return strings.TrimSpace(string(out)) == "active"
			}
		}
		return false
	}
	return steps(map[string]func() error{
		"disco": func() error {
			info := read("/proc/self/mountinfo")
			for _, m := range []string{"/", "/home"} {
				src := mountSource(info, m)
				if !strings.HasPrefix(src, "/dev/") {
					continue // overlay, zfs, rede: não dá para dizer
				}
				if real, err := filepath.EvalSymlinks(filepath.Join(root, src)); err == nil {
					src = real
				}
				enc := luks(root, filepath.Base(src), 0)
				v := protocol.PostureVolume{Mount: m, System: m == "/", Encrypted: &enc}
				if enc {
					v.Detail = "LUKS"
				}
				p.Volumes = append(p.Volumes, v)
			}
			if len(p.Volumes) == 0 {
				return errAbsent
			}
			return nil
		},
		"firewall": func() error {
			switch {
			case active("firewalld.service"):
				p.Firewall = &protocol.PostureFirewall{Name: "firewalld", Enabled: ptr(true)}
			case strings.EqualFold(iniValue(read("/etc/ufw/ufw.conf"), "", "ENABLED"), "yes"):
				p.Firewall = &protocol.PostureFirewall{Name: "ufw", Enabled: ptr(true)}
			case active("nftables.service") || active("iptables.service") || active("netfilter-persistent.service"):
				p.Firewall = &protocol.PostureFirewall{Name: "nftables/iptables", Enabled: ptr(true)}
			case exists("/etc/ufw/ufw.conf") || exists("/etc/firewalld"):
				p.Firewall = &protocol.PostureFirewall{Enabled: ptr(false)}
			default:
				return errAbsent // sem firewall instalado: pode haver regras postas por outro programa
			}
			return nil
		},
		"tentativas de senha": func() error {
			for _, jctl := range []string{"/usr/bin/journalctl", "/bin/journalctl"} {
				if !exists(jctl) {
					continue
				}
				out, err := run.Run(ctx, jctl, "-q", "--no-pager", "-o", "cat", "-t", "sshd", "-t", "sshd-session", "--since", "-24h", "-n", fmt.Sprint(5*guessRead))
				if err != nil {
					return err
				}
				p.Guesses, p.GuessesKnown = groupFailures(sshFailures(string(out))), true
				return nil
			}
			return errAbsent
		},
		"administradores": func() error {
			passwd := read("/etc/passwd")
			if passwd == "" {
				return errors.New("/etc/passwd ilegível")
			}
			p.Admins, p.AdminsKnown = linuxAdmins(passwd, read("/etc/group")), true
			p.NoPassword = emptyPasswords(read("/etc/shadow"))
			return nil
		},
		"ssh": func() error {
			on := active("ssh.service") || active("sshd.service") || active("ssh.socket") || active("sshd.socket")
			p.SSH = &on
			if !on {
				return nil
			}
			for _, exe := range []string{"/usr/sbin/sshd", "/usr/bin/sshd"} {
				if !exists(exe) {
					continue
				}
				out, err := run.Run(ctx, exe, "-T")
				if err != nil {
					return err
				}
				if v := sshdOption(string(out), "permitrootlogin"); v != "" {
					p.SSHRoot = ptr(v == "yes") // prohibit-password só aceita chave
				}
				if v := sshdOption(string(out), "passwordauthentication"); v != "" {
					p.SSHPassword = ptr(v == "yes")
				}
				return nil
			}
			return errAbsent
		},
		"logon automático": func() error {
			auto := false
			for _, f := range []string{"/etc/gdm3/custom.conf", "/etc/gdm3/daemon.conf", "/etc/gdm/custom.conf"} {
				auto = auto || isTrue(iniValue(read(f), "daemon", "AutomaticLoginEnable"))
			}
			for _, f := range []string{"/etc/lightdm/lightdm.conf"} {
				auto = auto || iniValue(read(f), "", "autologin-user") != ""
			}
			files, _ := filepath.Glob(filepath.Join(root, "/etc/sddm.conf.d/*.conf"))
			texts := []string{read("/etc/sddm.conf")}
			for _, f := range files {
				texts = append(texts, read(strings.TrimPrefix(f, filepath.Clean(root))))
			}
			for _, t := range texts {
				auto = auto || iniValue(t, "Autologin", "User") != ""
			}
			p.AutoLogon = &auto
			return nil
		},
		"controle de acesso": func() error {
			switch {
			case strings.TrimSpace(read("/sys/fs/selinux/enforce")) == "1":
				p.MAC = "SELinux"
			case strings.TrimSpace(read("/sys/module/apparmor/parameters/enabled")) == "Y":
				p.MAC = "AppArmor"
			default:
				p.MAC = "nenhum"
			}
			return nil
		},
	})
}

// luks diz se o dispositivo (dm-0, sda3) está em cima de uma cifra do dm-crypt, em qualquer
// camada (LVM sobre LUKS, por exemplo).
func luks(root, dev string, depth int) bool {
	if depth > 6 || dev == "" || dev == "." {
		return false
	}
	base := filepath.Join(root, "/sys/class/block", dev)
	if b, err := os.ReadFile(filepath.Join(base, "dm/uuid")); err == nil && strings.HasPrefix(string(b), "CRYPT-") { // #nosec G304 -- /sys
		return true
	}
	entries, err := os.ReadDir(filepath.Join(base, "slaves"))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if luks(root, e.Name(), depth+1) {
			return true
		}
	}
	return false
}
