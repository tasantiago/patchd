package protocol

import (
	"strings"
	"testing"
	"time"
)

func TestDropBadItemsTiraSoOsRuins(t *testing.T) {
	ok := MachineState{CollectedAt: time.Now(),
		Interfaces: []NetInterface{{Name: "eth0", IPv4: []string{"192.0.2.10/24"}}},
		Disks:      []Disk{{Mount: "/", TotalBytes: 10, FreeBytes: 5}},
		Users:      []LoggedUser{{Account: "ana.souza", Session: SessionSSH}},
		Errors:     []string{"usuários: sem utmp"},
	}
	if n, why := ok.DropBadItems(); n != 0 || why != nil || ok.Check() != nil {
		t.Fatalf("estado bom perdeu %d itens (%v)", n, ok.Check())
	}
	ruins := MachineState{CollectedAt: time.Now(),
		Interfaces: []NetInterface{
			{Name: "eth0"}, {Name: ""}, {Name: "x", MAC: "00:00"}, {Name: "y", IPv4: []string{"2001:db8::1/64"}},
			{Name: "z", IPv6: []string{"::ffff:192.0.2.1/128"}}, {Name: "w", IPv4: make([]string, MaxStateAddrs+1)},
		},
		Disks: []Disk{{Mount: "/"}, {Mount: ""}, {Mount: "/a", Model: "x\ty"}, {Mount: "/b", FreeBytes: 2, TotalBytes: 1},
			{Mount: strings.Repeat("a", MaxStateText+1)}},
		Users:  []LoggedUser{{Account: "a", Session: SessionRDP}, {Account: "", Session: SessionRDP}, {Account: "b", Session: "novo"}},
		Errors: []string{"e", "", "x\ny"},
	}
	if n, why := ruins.DropBadItems(); n != 13 || why == nil || !strings.Contains(why.Error(), "interface") {
		t.Fatalf("saíram %d (%v), queria 13", n, why)
	}
	if err := ruins.Check(); err != nil {
		t.Fatalf("o que ficou não passa: %v", err)
	}
	if len(ruins.Interfaces) != 1 || len(ruins.Disks) != 1 || len(ruins.Users) != 1 || len(ruins.Errors) != 1 {
		t.Fatalf("ficou: %+v", ruins)
	}
	var vazio MachineState
	if n, _ := vazio.DropBadItems(); n != 0 || vazio.Interfaces != nil {
		t.Fatal("estado vazio mudou")
	}
}
