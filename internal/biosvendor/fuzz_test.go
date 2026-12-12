package biosvendor

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O que sai de Finish passa sempre na conferência do protocolo: uma configuração estranha da
// BIOS (nome repetido ou longo, valor de várias linhas, opções demais) não pode derrubar o
// firmware inteiro do inventário no servidor.
func FuzzFinish(f *testing.F) {
	f.Add("Boot Mode", `\Advanced`, "UEFI", "UEFI\nLegacy", uint8(0), uint8(3))
	f.Add("Asset Tag", "", strings.Repeat("ç", 300), "", uint8(1), uint8(1))
	f.Add(" Nome ", "\x00\x7f", "linha 1\r\nlinha 2", "a\n\nb\na", uint8(0), uint8(70))
	kinds := []string{protocol.BIOSKindEnum, protocol.BIOSKindString, protocol.BIOSKindInteger, protocol.BIOSKindList}
	f.Fuzz(func(t *testing.T, name, path, value, possible string, kind, copies uint8) {
		var in []protocol.BIOSSetting
		for i := range int(copies%80) + 1 {
			s := protocol.BIOSSetting{Name: name, Path: path, Value: value, Kind: kinds[int(kind)%len(kinds)]}
			if i%2 == 1 {
				s.Name = name + strings.Repeat("x", i) // nomes que se repetem depois do corte
			}
			for p := range strings.SplitSeq(possible, "\n") {
				s.Possible = append(s.Possible, p, p+"!")
			}
			in = append(in, s)
		}
		out := Finish(in)
		fw := protocol.Firmware{Interface: protocol.FirmwareDell, Settings: out}
		if err := fw.Check(); err != nil {
			t.Fatalf("Finish deixou passar o que a conferência recusa: %v\n%+v", err, out)
		}
		if again := Finish(out); len(again) != len(out) {
			t.Fatalf("Finish não é estável: %d → %d", len(out), len(again))
		}
	})
}
