package diag

import (
	"net/netip"
	"testing"
)

// Num Mac de verdade: sem os servidores de DNS, o isolamento da rede cortaria o DNS junto.
func TestServidoresDeDNSDoMac(t *testing.T) {
	dns := DNSServers()
	t.Logf("%q", dns)
	if len(dns) == 0 {
		t.Fatal("nenhum servidor de DNS")
	}
	for _, d := range dns {
		if _, err := netip.ParseAddr(d); err != nil {
			t.Error(err)
		}
	}
}
