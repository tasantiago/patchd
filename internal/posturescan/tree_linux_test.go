package posturescan

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// arvore monta uma raiz de mentira.
func arvore(t *testing.T, arqs map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for n, v := range arqs {
		f := filepath.Join(root, n)
		if err := os.MkdirAll(filepath.Dir(f), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(f, []byte(v), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// Um Linux com LVM sobre LUKS, ufw, SSH com root por senha e logon automático no GDM.
func TestColetaDoLinux(t *testing.T) {
	root := arvore(t, map[string]string{
		"/proc/self/mountinfo": "1 0 253:1 / / rw - ext4 /dev/dm-1 rw\n2 1 8:3 / /home rw - ext4 /dev/sda3 rw\n",
		"/dev/dm-1":            "", "/dev/sda3": "",
		"/sys/class/block/dm-1/dm/uuid":           "LVM-abc",
		"/sys/class/block/dm-1/slaves/dm-0/x":     "",
		"/sys/class/block/dm-0/dm/uuid":           "CRYPT-LUKS2-abc",
		"/etc/ufw/ufw.conf":                       "ENABLED=yes\n",
		"/etc/passwd":                             "root:x:0:0::/root:/bin/bash\n",
		"/etc/group":                              "sudo:x:27:ana\n",
		"/etc/shadow":                             "root:*:1::\n",
		"/etc/gdm3/custom.conf":                   "[daemon]\nAutomaticLoginEnable=true\n",
		"/sys/module/apparmor/parameters/enabled": "Y\n",
		"/usr/bin/systemctl":                      "", "/usr/sbin/sshd": "", "/usr/bin/journalctl": "",
	})
	var p protocol.Posture
	errs := collectLinux(t.Context(), roteiro{"/usr/bin/systemctl is-active ssh.service": "active\n",
		"/usr/bin/journalctl -q --no-pager -o cat -t sshd -t sshd-session --since -24h -n 10000": strings.Repeat("Failed password for root from 203.0.113.9 port 22 ssh2\n", 30),
		"/usr/sbin/sshd -T": "permitrootlogin yes\npasswordauthentication yes\n"}, root, &p)
	if len(errs) != 0 {
		t.Fatal(errs)
	}
	if !p.GuessesKnown || len(p.Guesses) != 1 || p.Guesses[0].From != "203.0.113.9" {
		t.Errorf("tentativas: %+v", p.Guesses)
	}
	if len(p.Volumes) != 2 || !*p.Volumes[0].Encrypted || *p.Volumes[1].Encrypted {
		t.Errorf("volumes: %+v", p.Volumes)
	}
	if p.Firewall.Name != "ufw" || !*p.Firewall.Enabled || !*p.SSH || !*p.SSHRoot || !*p.SSHPassword || !*p.AutoLogon || p.MAC != "AppArmor" || len(p.Admins) != 2 {
		t.Errorf("%+v", p)
	}
	// Sem firewall nenhum instalado: não se sabe (pode haver regras de outro programa).
	p = protocol.Posture{}
	collectLinux(t.Context(), roteiro{}, arvore(t, map[string]string{"/etc/passwd": "root:x:0:0::/root:/bin/bash\n"}), &p)
	if p.Firewall != nil || p.MAC != "nenhum" || *p.SSH {
		t.Errorf("mínimo: %+v", p)
	}
}
