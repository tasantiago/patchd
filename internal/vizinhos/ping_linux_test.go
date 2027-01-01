package vizinhos

import (
	"net/netip"
	"os"
	"os/exec"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// O TTL de cada sistema, pelo ping de verdade numa rede só do teste (unshare -n), em que o próprio Linux responde com o TTL
// do Windows e com o da placa.
func TestTTLDeVerdade(t *testing.T) {
	if os.Getenv("PATCHD_TESTE_NETNS") != "1" {
		if os.Geteuid() != 0 {
			t.Skip("precisa de root")
		}
		cmd := exec.Command("unshare", "-n", os.Args[0], "-test.run=^TestTTLDeVerdade$", "-test.v")
		cmd.Env = append(os.Environ(), "PATCHD_TESTE_NETNS=1")
		out, err := cmd.CombinedOutput()
		if err != nil && (strings.Contains(string(out), "unshare failed") || strings.Contains(string(out), "SEM_REDE")) {
			t.Skipf("esta máquina não deixa criar a rede do teste: %s", out)
		}
		if err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	fd, err := unix.Socket(unix.AF_INET, unix.SOCK_DGRAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer unix.Close(fd)
	r, _ := unix.NewIfreq("lo")
	r.SetUint16(unix.IFF_UP)
	if err := unix.IoctlIfreq(fd, unix.SIOCSIFFLAGS, r); err != nil {
		t.Fatalf("SEM_REDE: %v", err)
	}
	a, b := netip.MustParseAddr("127.0.0.1"), netip.MustParseAddr("127.0.0.7")
	for _, c := range []struct {
		texto string
		ttl   int
	}{{"255", 255}, {"128", 128}, {"64", 64}} {
		if err := os.WriteFile("/proc/sys/net/ipv4/ip_default_ttl", []byte(c.texto), 0o644); err != nil {
			t.Fatalf("SEM_REDE: %v", err)
		}
		got, err := pingAll(t.Context(), []netip.Addr{a, b})
		if err != nil || got[a] != c.ttl || got[b] != c.ttl {
			t.Errorf("TTL %d: %v %v", c.ttl, got, err)
		}
	}
}
