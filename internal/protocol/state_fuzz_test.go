package protocol

import (
	"testing"
	"time"
)

// Depois de NormalizeTexts e DropBadItems, um estado com collected_at e dentro dos limites de
// quantidade sempre passa no Check: nenhum item com defeito leva o estado inteiro junto (o
// que derrubaria a rede, os discos e os usuários da página da máquina). E os itens que
// ficaram passaram cada um na própria conferência, sem que a limpeza invente item.
func FuzzEstadoItemRuim(f *testing.F) {
	f.Add("eth0", "00:15:5d:01:02:03", "192.0.2.10/24", "2001:db8::1/64", "C:", "NTFS", `EXEMPLO\ana`, "console", "erro")
	f.Add("", "00:00", "192.0.2.300/24", "fe80::1%eth0/64", "", "x\ty", "", "futuro", "")
	f.Add("a\x00b", "zz", "::ffff:192.0.2.1/128", "192.0.2.1/32", "\xff", "\r\n", "b\x7f", "rdp", "\n")
	f.Fuzz(func(t *testing.T, ifName, mac, v4, v6, mount, fs, account, session, errText string) {
		st := MachineState{CollectedAt: time.Now(),
			Interfaces: []NetInterface{{Name: ifName, MAC: mac, IPv4: []string{v4}, IPv6: []string{v6}}, {Name: "eth9"}},
			Disks:      []Disk{{Mount: mount, FS: fs, TotalBytes: 10, FreeBytes: 20}, {Mount: "/"}},
			Users:      []LoggedUser{{Account: account, Session: session}, {Account: "bia", Session: SessionSSH}},
			Errors:     []string{errText, "ok"},
		}
		st.NormalizeTexts()
		before := len(st.Interfaces) + len(st.Disks) + len(st.Users) + len(st.Errors)
		dropped, why := st.DropBadItems()
		if err := st.Check(); err != nil {
			t.Fatalf("estado recusado inteiro depois da limpeza: %v (%+v)", err, st)
		}
		after := len(st.Interfaces) + len(st.Disks) + len(st.Users) + len(st.Errors)
		if before-after != dropped || (dropped > 0) != (why != nil) {
			t.Fatalf("contagem: antes %d, depois %d, saíram %d, motivo %v", before, after, dropped, why)
		}
		if len(st.Interfaces) < 1 || len(st.Disks) < 1 || len(st.Users) < 1 || len(st.Errors) < 1 {
			t.Fatalf("o item bom saiu junto: %+v", st)
		}
		if d, _ := st.DropBadItems(); d != 0 {
			t.Fatalf("segunda limpeza tirou %d", d)
		}
	})
}
