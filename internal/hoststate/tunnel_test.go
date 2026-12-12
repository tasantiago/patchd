package hoststate

import (
	"net"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Os túneis do Linux têm um "endereço de hardware" de 4 bytes (sit0, gre0, ipip: o IPv4 da
// ponta) ou 16 (ip6tnl0), que net.ParseMAC recusa: antes o MAC ia assim e o servidor
// descartava o estado inteiro da máquina em todo check-in. Agora o túnel parado sai da
// lista, e o que tem endereço fica, sem o MAC.
func TestTuneisDoLinuxNaoDerrubamOEstado(t *testing.T) {
	up := net.FlagUp | net.FlagPointToPoint
	raw := []netIf{
		{name: "sit0", mac: net.HardwareAddr{0, 0, 0, 0}},                                             // parado, sem endereço
		{name: "ip6tnl0", mac: make(net.HardwareAddr, 16)},                                            // idem, 16 bytes
		{name: "gre1", mac: net.HardwareAddr{192, 0, 2, 1}, flags: up, addrs: pfx("198.51.100.1/30")}, // túnel em uso
		{name: "eth0", mac: mac("00:15:5d:01:02:03"), flags: net.FlagUp | net.FlagBroadcast, addrs: pfx("192.0.2.10/24")},
	}
	got := selectInterfaces(raw)
	if len(got) != 2 || got[0].Name != "eth0" || got[1].Name != "gre1" {
		t.Fatalf("interfaces: %+v (quer eth0 e gre1)", got)
	}
	if got[1].MAC != "" || got[1].LocalMAC || len(got[1].IPv4) != 1 {
		t.Errorf("gre1: %+v (sem MAC, com o endereço)", got[1])
	}
	s := protocol.MachineState{CollectedAt: testTime, Interfaces: got, Disks: []protocol.Disk{}}
	if err := s.Check(); err != nil {
		t.Errorf("o servidor recusaria o estado: %v", err)
	}
}
