package protocol

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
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
		"porta":      func(n *Neighbor) { n.Ports = []int{8080} },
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

// A normalização deixa passar o estado com textos longos (acentos) e de várias linhas, sem
// partir um caractere; sem ela, a conferência recusaria o estado inteiro.
func TestTextosDoEstadoNormalizados(t *testing.T) {
	longo := strings.Repeat("ção", 200)
	s := MachineState{CollectedAt: time.Now(), Interfaces: []NetInterface{{Name: "Ethernet\tprincipal"}},
		Disks:  []Disk{{Mount: "C:\\", Model: longo, TotalBytes: 10}},
		Users:  []LoggedUser{{Account: "EXEMPLO\\ana.souza", DisplayName: "Ana\nSouza", Session: SessionConsole}},
		Errors: []string{"discos: Get-PhysicalDisk falhou:\r\n" + longo}}
	if s.Check() == nil {
		t.Fatal("o estado de exemplo já passava: o teste não prova nada")
	}
	s.NormalizeTexts()
	if err := s.Check(); err != nil {
		t.Fatalf("normalizado e ainda recusado: %v", err)
	}
	if !utf8.ValidString(s.Errors[0]) || len(s.Errors[0]) > MaxStateText || strings.ContainsAny(s.Errors[0]+s.Users[0].DisplayName, "\r\n\t") {
		t.Fatalf("texto: %q", s.Errors[0])
	}
	if s.Users[0].DisplayName != "Ana Souza" || s.Interfaces[0].Name != "Ethernet principal" {
		t.Fatalf("o curto mudou demais: %q %q", s.Users[0].DisplayName, s.Interfaces[0].Name)
	}
}
