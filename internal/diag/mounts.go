package diag

import (
	"slices"
	"strings"
)

// mount é uma partição de disco montada.
type mount struct {
	point    string
	readOnly bool // a partição inteira, e não só este ponto
}

// diskFS: os sistemas de arquivos de disco; os outros (proc, tmpfs, squashfs, a rede) não contam.
var diskFS = []string{"ext2", "ext3", "ext4", "xfs", "btrfs", "f2fs"}

// parseMounts lê o /proc/<pid>/mountinfo. Cada partição uma vez, no primeiro lugar em que está montada.
func parseMounts(text string) (out []mount) {
	seen := map[string]bool{}
	for line := range strings.Lines(text) {
		left, right, ok := strings.Cut(line, " - ")
		l, r := strings.Fields(left), strings.Fields(right)
		if !ok || len(l) < 6 || len(r) < 3 || !slices.Contains(diskFS, r[0]) || seen[l[2]] {
			continue
		}
		seen[l[2]] = true
		out = append(out, mount{point: unescapeMount(l[4]), readOnly: slices.Contains(strings.Split(r[2], ","), "ro")})
	}
	return out
}

// unescapeMount: o espaço e a tabulação do caminho vêm em octal (\040).
func unescapeMount(s string) string {
	return strings.NewReplacer(`\040`, " ", `\011`, "\t", `\012`, "\n", `\134`, `\`).Replace(s)
}

// readOnlyMounts: as partições só para leitura que o /etc/fstab não pediu assim. O ext4 faz isso sozinho quando acha erro no disco, para
// não estragar mais (errors=remount-ro).
func readOnlyMounts(list []mount, fstab string) (out []string) {
	asked := map[string]bool{}
	for line := range strings.Lines(fstab) {
		f := strings.Fields(line)
		if len(f) >= 4 && !strings.HasPrefix(f[0], "#") && slices.Contains(strings.Split(f[3], ","), "ro") {
			asked[unescapeMount(f[1])] = true
		}
	}
	for _, m := range list {
		if m.readOnly && !asked[m.point] {
			out = append(out, m.point)
		}
	}
	return out
}
