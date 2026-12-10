package protocol

import (
	"strings"
	"testing"
	"time"
)

func TestConfiguracaoDoRustDesk(t *testing.T) {
	const chave = "bsid/WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA="
	for s, ok := range map[string]bool{
		"rustdesk.exemplo.local": true, "10.0.0.5": true, "rd:21116": true, "rd.exemplo.local:21116": true,
		"": false, "rd:0": false, "rd:70000": false, "rd:021116": false, "-rd": false, "rd exemplo": false,
		"rd;calc.exe": false, "rd/x": false, "https://rd": false, strings.Repeat("a", 300): false,
	} {
		if (ValidRustDeskServer(s) == nil) != ok {
			t.Errorf("servidor %q: esperado %v", s, ok)
		}
	}
	for k, ok := range map[string]bool{chave: true, "": false, "abc": false, chave[:43]: false, chave + "=": false,
		"bsid_WMCdF6DTRkubDnogxmV2Fix7Hoq8NNdEEOAoJA=": false} {
		if (ValidRustDeskKey(k) == nil) != ok {
			t.Errorf("chave %q: esperado %v", k, ok)
		}
	}
	if (RemoteAccess{Server: "rd", Key: chave}).Check() != nil || (RemoteAccess{Server: "rd"}).Check() == nil {
		t.Error("Check da configuração")
	}
	if (RemoteAccess{Server: "rd", Key: chave, Relay: "203.0.113.10:21116"}).Check() != nil ||
		(RemoteAccess{Server: "rd", Key: chave, Relay: "203.0.113.10:65535"}).Check() == nil {
		t.Error("Check do relé (o hbbr na porta seguinte)")
	}
	agora := time.Now()
	for _, c := range []struct {
		s  RemoteAccessState
		ok bool
	}{
		{RemoteAccessState{Installed: true, ID: "123456789", Configured: true, Server: "rd", CheckedAt: agora}, true},
		{RemoteAccessState{CheckedAt: agora}, true},
		{RemoteAccessState{ID: "12 34", CheckedAt: agora}, false},
		{RemoteAccessState{ID: "123456789"}, false},
		{RemoteAccessState{Server: "a b", CheckedAt: agora}, false},
		{RemoteAccessState{Error: strings.Repeat("x", 300), CheckedAt: agora}, false},
	} {
		if (c.s.Check() == nil) != c.ok {
			t.Errorf("%+v: esperado %v", c.s, c.ok)
		}
		st := MachineState{CollectedAt: agora, RemoteAccess: &c.s}
		if (st.Check() == nil) != c.ok {
			t.Errorf("no estado %+v: esperado %v", c.s, c.ok)
		}
	}
}
