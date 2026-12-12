package vizinhos

import (
	"context"
	"os"
	"testing"
)

// O /proc/net/arp de verdade: lido sem erro, e cada entrada com IPv4 e MAC de placa.
func TestTabelaARPDoLinux(t *testing.T) {
	if _, err := os.Stat("/proc/net/arp"); err != nil {
		t.Skip("sem /proc/net/arp:", err)
	}
	list, err := readARP(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range list {
		if !e.IP.Is4() || normMAC(e.MAC) != e.MAC {
			t.Errorf("entrada fora do formato: %+v", e)
		}
	}
}
