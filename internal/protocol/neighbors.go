package protocol

import (
	"errors"
	"fmt"
	"net/netip"
	"regexp"
	"slices"
	"time"
)

// Os vizinhos (docs/vizinhos.md): as máquinas que o agente vê em volta, na mesma rede, para
// o painel mostrar as que ainda não têm o agente.

// CapabilityNeighbors: o agente executa o job vizinhos (a varredura da rede dele).
const CapabilityNeighbors = "vizinhos-v1"

// MaxNeighbors: quantos vizinhos vão num estado.
const MaxNeighbors = 256

// NeighborPorts: as portas sondadas nos vizinhos (as da descoberta do servidor): 445 e 3389 do
// Windows, 5986 do WinRM HTTPS e 22 do SSH.
var NeighborPorts = []int{445, 3389, 5986, 22}

// As fontes de um vizinho.
const (
	NeighborARP   = "arp"       // estava na tabela ARP da máquina (sem pacote a mais na rede)
	NeighborSweep = "varredura" // respondeu na varredura pedida pelo painel (job vizinhos)
)

// Neighbor: uma máquina vista em volta.
type Neighbor struct {
	IP     string    `json:"ip"`
	MAC    string    `json:"mac,omitempty"`  // aa:bb:cc:dd:ee:ff
	Name   string    `json:"name,omitempty"` // o nome pelo DNS reverso, visto da máquina
	Ports  []int     `json:"ports,omitempty"`
	Source string    `json:"source"`
	SeenAt time.Time `json:"seen_at"`
}

var (
	macPattern  = regexp.MustCompile(`^[0-9a-f]{2}(:[0-9a-f]{2}){5}$`)
	hostPattern = regexp.MustCompile(`^[A-Za-z0-9_]([A-Za-z0-9_.-]{0,252})$`)
)

// Check confere o vizinho.
func (n Neighbor) Check() error {
	a, err := netip.ParseAddr(n.IP)
	switch {
	case err != nil || !a.Is4():
		return fmt.Errorf("vizinho: IPv4 inválido %q", n.IP)
	case a.IsLoopback() || a.IsMulticast() || a.IsUnspecified() || a == netip.AddrFrom4([4]byte{255, 255, 255, 255}):
		return fmt.Errorf("vizinho: endereço %s não é de uma máquina", n.IP)
	case n.MAC != "" && !macPattern.MatchString(n.MAC):
		return fmt.Errorf("vizinho: MAC inválido %q", n.MAC)
	case n.Name != "" && !hostPattern.MatchString(n.Name):
		return fmt.Errorf("vizinho: nome inválido %q", n.Name)
	case n.Source != NeighborARP && n.Source != NeighborSweep:
		return fmt.Errorf("vizinho: fonte %q desconhecida", n.Source)
	case n.SeenAt.IsZero():
		return errors.New("vizinho: seen_at ausente")
	case len(n.Ports) > len(NeighborPorts):
		return errors.New("vizinho: portas demais")
	}
	for _, p := range n.Ports {
		if !slices.Contains(NeighborPorts, p) {
			return fmt.Errorf("vizinho: porta %d fora da lista", p)
		}
	}
	return nil
}

// GuessOS: o palpite de sistema pelas portas que responderam ("windows", "ssh" ou "").
func GuessOS(ports []int) string {
	switch {
	case slices.Contains(ports, 445) || slices.Contains(ports, 3389) || slices.Contains(ports, 135) || slices.Contains(ports, 5986):
		return "windows"
	case slices.Contains(ports, 22):
		return "ssh"
	}
	return ""
}
