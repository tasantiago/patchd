package vizinhos

import (
	"context"
	"net/netip"
	"os"
	"runtime"
	"testing"
	"time"
)

// O ping de verdade neste sistema: o próprio computador responde com o TTL do sistema dele, e é disso que o palpite depende.
func TestPingDeVerdade(t *testing.T) {
	if !CanPing() {
		if os.Geteuid() == 0 || runtime.GOOS != "linux" {
			t.Fatal("este sistema devia deixar pingar")
		}
		t.Skip("no Linux, precisa de root")
	}
	want := 64
	if runtime.GOOS == "windows" {
		want = 128
	}
	self := netip.MustParseAddr("127.0.0.1")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	got, err := pingAll(ctx, []netip.Addr{self})
	if err != nil || got[self] != want || len(got) != 1 {
		t.Fatalf("%v %v: esperava o %v, com TTL %d", got, err, self, want)
	}
	if got, err := pingAll(ctx, nil); err != nil || len(got) != 0 {
		t.Errorf("sem endereço: %v %v", got, err)
	}
	stop, desiste := context.WithCancel(ctx)
	desiste()
	if _, err := pingAll(stop, []netip.Addr{self, self, self}); err == nil {
		t.Error("parado no meio, não disse")
	}
}

// A tabela ARP de verdade: o que vier tem endereço e MAC no formato.
func TestTabelaARPDeVerdade(t *testing.T) {
	l, err := readARP(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l {
		if !e.IP.Is4() || normMAC(e.MAC) != e.MAC {
			t.Errorf("%+v", e)
		}
	}
	t.Logf("%d entrada(s)", len(l))
}
