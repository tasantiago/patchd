package diag

import (
	"slices"
	"testing"
)

func TestParticoesSoParaLeitura(t *testing.T) {
	const info = `26 1 8:2 / / ro,relatime shared:1 - ext4 /dev/sda2 ro,errors=remount-ro
27 26 0:5 / /dev rw,nosuid shared:2 - devtmpfs udev rw,size=4006864k
28 26 7:0 / /snap/firefox/4848 ro,nodev shared:3 - squashfs /dev/loop0 ro,errors=continue
29 26 8:3 / /home rw,relatime shared:4 - ext4 /dev/sda3 rw
30 26 8:3 /outro /srv/casa rw,relatime shared:4 - ext4 /dev/sda3 rw
31 26 8:4 / /dados\040antigos ro,relatime shared:5 - xfs /dev/sda4 ro,attr2
32 26 8:5 / /arquivo ro,relatime shared:6 - ext4 /dev/sda5 ro
linha curta
`
	l := parseMounts(info)
	var pontos []string
	for _, m := range l {
		pontos = append(pontos, m.point)
	}
	if !slices.Equal(pontos, []string{"/", "/home", "/dados antigos", "/arquivo"}) {
		t.Errorf("partições: %q", pontos)
	}
	const fstab = "# comentario\nUUID=1 / ext4 errors=remount-ro 0 1\nUUID=5 /arquivo ext4 defaults,ro 0 2\nUUID=9 none swap sw 0 0\n"
	if got := readOnlyMounts(l, fstab); !slices.Equal(got, []string{"/", "/dados antigos"}) {
		t.Errorf("só leitura sem ninguém pedir: %q", got)
	}
	if got := readOnlyMounts(parseMounts("26 1 8:2 / / rw - ext4 /dev/sda2 rw\n"), ""); got != nil {
		t.Errorf("em ordem: %q", got)
	}
}
