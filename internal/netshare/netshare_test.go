package netshare

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestEnderecoDaPasta(t *testing.T) {
	for path, quer := range map[string]string{`\\arq01\dados\ana`: "arq01 445", `\\arq01.exemplo.local\dados`: "arq01.exemplo.local 445", `//192.0.2.7/x`: "192.0.2.7 445", `\\nuvem.exemplo@SSL\DavWWWRoot`: "nuvem.exemplo ",
		`\\tsclient\C`: "", `\\wsl$\ubuntu`: "", `\\arq01`: "", `\\arq01\`: "", `C:\x`: "", `\\`: "", ``: ""} {
		s, ok := smbShare("p", "M:", path)
		if got := s.Host + " " + s.Port; ok != (quer != "") || ok && got != quer {
			t.Errorf("%q: %v %q", path, ok, got)
		}
	}
}

func TestMontagens(t *testing.T) {
	ver := func(l []Share) string {
		var s []string
		for _, x := range l {
			s = append(s, x.Host+":"+x.Port+" em "+x.Drive+" de "+x.Path)
		}
		return strings.Join(s, "\n")
	}
	linux := "proc /proc proc rw 0 0\n//arq01/dados\\040gerais /mnt/dados\\040gerais cifs rw,username=ana 0 0\narq02:/export /srv nfs4 rw 0 0\n[2001:db8::7]:/x /x nfs rw 0 0\n/dev/sda1 / ext4 rw 0 0\nquebrada\n"
	if got := ver(linuxMounts(linux)); got != "arq01:445 em /mnt/dados gerais de \\\\arq01\\dados gerais\narq02:2049 em /srv de arq02:/export\n2001:db8::7:2049 em /x de [2001:db8::7]:/x" {
		t.Errorf("linux:\n%s", got)
	}
	mac := "/dev/disk3s1s1 on / (apfs, sealed, local)\n//EXEMPLO;ana@arq01/dados on /Volumes/dados (smbfs, nodev, mounted by ana)\narq02:/export on /Volumes/x (nfs)\nmap auto_home on /System/Volumes/Data/home (autofs, automounted)\n"
	if got := ver(macMounts(mac)); got != "arq01:445 em /Volumes/dados de \\\\arq01\\dados\narq02:2049 em /Volumes/x de arq02:/export" {
		t.Errorf("mac (sem a conta):\n%s", got)
	}
}

// Um servidor que atende, um que recusa e um nome que não existe; a pasta só se abre no que atende, e cada
// servidor é procurado uma vez.
func TestConfere(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	fechada, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_, morta, _ := net.SplitHostPort(fechada.Addr().String())
	_ = fechada.Close()
	_, viva, _ := net.SplitHostPort(l.Addr().String())
	abertas := make(chan string, 9)
	got := check(t.Context(), []Share{{Drive: "A:", Host: "127.0.0.1", Port: viva}, {Drive: "B:", Host: "127.0.0.1", Port: morta}, {Drive: "C:", Host: "nao-existe.invalid", Port: viva},
		{Drive: "D:", Host: "127.0.0.1", Port: viva}, {Drive: "E:", Host: "nuvem"}}, func(_ context.Context, s Share) (string, string) {
		abertas <- s.Drive
		if s.Drive == "D:" {
			return protocol.ShareDenied, "motivo"
		}
		return "", ""
	})
	quer := []string{"", protocol.ShareNoServer, protocol.ShareNoName, protocol.ShareDenied, ""}
	for i, q := range quer {
		if got[i].Problem != q {
			t.Errorf("%s: %+v, queria %q", got[i].Drive, got[i], q)
		}
	}
	if len(abertas) != 3 {
		t.Errorf("abriu %d", len(abertas))
	}
	if x := check(t.Context(), make([]Share, 50), nil); len(x) != protocol.MaxDiagShares {
		t.Errorf("limite: %d", len(x))
	}
}

func TestErrosDoWindows(t *testing.T) {
	for code, quer := range map[uint32]string{5: protocol.ShareDenied, 53: protocol.ShareNoServer, 67: protocol.ShareGone, 1326: protocol.SharePassword, 1330: protocol.ShareExpired, 1219: protocol.ShareConflict, 1398: protocol.ShareClock,
		1909: protocol.ShareLocked, 1311: protocol.ShareNoDomain, 9999: protocol.ShareOther} {
		if got := winProblem(code); got != quer {
			t.Errorf("%d: %s", code, got)
		}
	}
}

func TestPastasDesteComputador(t *testing.T) {
	l, err := Read(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d pastas", len(l))
}
