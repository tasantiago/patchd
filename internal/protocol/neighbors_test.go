package protocol

import (
	"strings"
	"testing"
	"time"
)

func TestVizinho(t *testing.T) {
	agora := time.Now()
	bom := Neighbor{IP: "192.0.2.20", MAC: "aa:bb:cc:dd:ee:ff", Name: "pc-sala-12.exemplo.local", Ports: []int{445, 3389}, Source: NeighborARP, SeenAt: agora}
	if err := bom.Check(); err != nil {
		t.Fatal(err)
	}
	for nome, mexe := range map[string]func(*Neighbor){
		"ipv6":       func(n *Neighbor) { n.IP = "2001:db8::1" },
		"loopback":   func(n *Neighbor) { n.IP = "127.0.0.1" },
		"multicast":  func(n *Neighbor) { n.IP = "224.0.0.251" },
		"broadcast":  func(n *Neighbor) { n.IP = "255.255.255.255" },
		"zero":       func(n *Neighbor) { n.IP = "0.0.0.0" },
		"mac":        func(n *Neighbor) { n.MAC = "AA-BB-CC-DD-EE-FF" },
		"nome":       func(n *Neighbor) { n.Name = "<script>" },
		"nome longo": func(n *Neighbor) { n.Name = strings.Repeat("a", 300) },
		"porta":      func(n *Neighbor) { n.Ports = []int{80} },
		"fonte":      func(n *Neighbor) { n.Source = "palpite" },
		"sem data":   func(n *Neighbor) { n.SeenAt = time.Time{} },
	} {
		n := bom
		mexe(&n)
		if n.Check() == nil {
			t.Errorf("%s: aceito", nome)
		}
	}
	st := MachineState{CollectedAt: agora, Neighbors: make([]Neighbor, MaxNeighbors+1)}
	if st.Check() == nil {
		t.Error("vizinhos demais aceitos")
	}
	st.Neighbors = []Neighbor{bom, {IP: "x"}}
	if st.Check() == nil {
		t.Error("vizinho inválido no estado aceito")
	}
	for ports, quer := range map[string]string{"445": "windows", "5986": "windows", "22": "ssh", "": ""} {
		var ps []int
		switch ports {
		case "445":
			ps = []int{445}
		case "5986":
			ps = []int{5986}
		case "22":
			ps = []int{22}
		}
		if GuessOS(ps) != quer {
			t.Errorf("GuessOS(%v) = %q", ps, GuessOS(ps))
		}
	}
}
