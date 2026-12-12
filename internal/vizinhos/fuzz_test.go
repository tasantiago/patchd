package vizinhos

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// FuzzTabelaARP: nenhuma saída do arp ou do /proc/net/arp derruba a leitura, e toda entrada
// lida vira um vizinho que passa na conferência do protocolo (o servidor não a descarta).
func FuzzTabelaARP(f *testing.F) {
	f.Add("  192.0.2.1             00-11-22-33-44-55     dinâmico\r\n")
	f.Add("? (192.0.2.1) at 0:11:22:3:44:55 on en0 ifscope [ethernet]\n")
	f.Add("IP address HW type Flags HW address Mask Device\n192.0.2.1 0x1 0x2 00:11:22:33:44:55 * eth0\n")
	f.Add("? (300.1.1.1) at ff:ff:ff:ff:ff:ff on en0\n")
	f.Fuzz(func(t *testing.T, text string) {
		for _, list := range [][]Entry{ParseArpA(text), ParseProcARP(strings.NewReader(text))} {
			for _, e := range list {
				n := protocol.Neighbor{IP: e.IP.String(), MAC: e.MAC, Source: protocol.NeighborARP, SeenAt: time.Unix(1, 0)}
				if !e.IP.Is4() || e.MAC == "" {
					t.Fatalf("entrada sem IPv4 ou MAC: %+v", e)
				}
				if e.IP.IsLoopback() || e.IP.IsMulticast() || e.IP.IsUnspecified() || e.IP.String() == "255.255.255.255" {
					continue // o vigia filtra pela rede da máquina antes de mandar
				}
				if err := n.Check(); err != nil {
					t.Fatalf("entrada lida que o servidor recusaria: %+v: %v", e, err)
				}
			}
		}
		_ = cleanName(text)
	})
}
