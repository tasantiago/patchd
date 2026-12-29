package bioschange

import (
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/protocol"
)

func placa(versao string, senha, seguro *bool, valores ...string) *protocol.Hardware {
	fw := &protocol.Firmware{Interface: protocol.FirmwareHP, AdminPassword: senha, SecureBoot: seguro}
	for i := 0; i+1 < len(valores); i += 2 {
		fw.Settings = append(fw.Settings, protocol.BIOSSetting{Name: valores[i], Value: valores[i+1], Kind: protocol.BIOSKindEnum, Possible: []string{"Disable", "Enable"}})
	}
	return &protocol.Hardware{SerialNumber: "BRJ1", BIOSVersion: versao, Firmware: fw}
}

func TestDiff(t *testing.T) {
	sim, nao := true, false
	antes := placa("1.0", &sim, &sim, "USB Storage Boot", "Disable", "Fast Boot", "Enable", "Sumiu", "Enable")
	depois := placa("1.0", &nao, &nao, "USB Storage Boot", "Enable", "Fast Boot", "Disable", "Nova", "Enable")
	quer := []Change{{Name: Password, From: "com senha", To: "sem senha", Weaker: true}, {Name: SecureBoot, From: "ligada", To: "desligada", Weaker: true},
		{Name: "USB Storage Boot", From: "Disable", To: "Enable", Weaker: true}, {Name: "Fast Boot", From: "Enable", To: "Disable"}}
	if d := Diff(antes, depois); !slices.Equal(d, quer) {
		t.Errorf("%+v", d)
	}
	for _, c := range Diff(depois, antes) {
		if c.Weaker {
			t.Errorf("fechar não enfraquece: %+v", c)
		}
	}
	if d := Diff(antes, placa("1.1", &sim, &sim, "Fast Boot", "Enable")); len(d) != 1 || d[0].Name != Version || d[0].Text() != "Versão da BIOS: 1.0 → 1.1" {
		t.Errorf("a versão: %+v", d)
	}
	// O que não se sabe não mudou.
	outra := placa("1.0", &nao, &nao)
	outra.SerialNumber = "BRJ2"
	ordem := placa("1.0", nil, nil, "Boot Order", "a")
	ordem.Firmware.Settings[0].Kind = protocol.BIOSKindList
	ordem2 := placa("1.0", nil, nil, "Boot Order", "b")
	ordem2.Firmware.Settings[0].Kind = protocol.BIOSKindList
	leitura := placa("1.0", nil, nil, "Sensor", "b")
	leitura.Firmware.Settings[0].ReadOnly = true
	for i, x := range [][2]*protocol.Hardware{{nil, depois}, {antes, nil}, {{}, depois}, {antes, {SerialNumber: "BRJ1"}}, {antes, outra}, {antes, placa("", nil, nil)}, {ordem, ordem2},
		{placa("1.0", nil, nil, "Sensor", "a"), leitura}, {antes, antes}} {
		if d := Diff(x[0], x[1]); len(d) != 0 {
			t.Errorf("caso %d: %+v", i, d)
		}
	}
	muitas, outras := placa("1.0", nil, nil), placa("1.0", nil, nil)
	for i := range 3 * Max {
		n := string(rune('A' + i%26))
		muitas.Firmware.Settings = append(muitas.Firmware.Settings, protocol.BIOSSetting{Name: n + string(rune(0x100+i)), Value: "1", Kind: protocol.BIOSKindEnum})
		outras.Firmware.Settings = append(outras.Firmware.Settings, protocol.BIOSSetting{Name: n + string(rune(0x100+i)), Value: "2", Kind: protocol.BIOSKindEnum})
	}
	if d := Diff(muitas, outras); len(d) != Max {
		t.Errorf("%d mudanças", len(d))
	}
}

func TestAttribute(t *testing.T) {
	novas := func() []Change {
		return []Change{{Name: Password, To: "com senha"}, {Name: SecureBoot, To: "desligada", Weaker: true}, {Name: "Fast Boot", To: "Disable"}, {Name: "NumLock", To: "Enable"}}
	}
	causas := func(l []Change) (out []string) {
		for _, c := range l {
			out = append(out, c.Cause)
		}
		return out
	}
	l := novas()
	Attribute(l, []Asked{{Job: 9, Changes: []biosconfig.Change{{Name: "NumLock", Value: "Disable"}}}, {Job: 7, Password: true}, {Job: 5, Changes: []biosconfig.Change{{Name: "Fast Boot", Value: "Disable"}, {Name: "Secure Boot", Value: "Disable"}}}})
	if !slices.Equal(causas(l), []string{ByPatchd, ByPatchd, ByPatchd, Outside}) || l[0].Job != 7 || l[1].Job != 5 || l[3].Job != 0 {
		t.Errorf("%+v", l)
	}
	// A senha que sumiu não é de um job que gravou uma senha.
	l = []Change{{Name: Password, To: "sem senha", Weaker: true}}
	if Attribute(l, []Asked{{Job: 7, Password: true}}); l[0].Cause != Outside {
		t.Errorf("%+v", l)
	}
	l = append(novas(), Change{Name: Version})
	if Attribute(l, nil); l[0].Cause != ByVersion || l[4].Cause != ByVersion {
		t.Errorf("%+v", l)
	}
}
