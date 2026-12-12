package inventory

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O mesmo do biosvendor.FuzzFinish, para o caminho da HP: o que sai de hpBIOSSettings passa
// sempre na conferência do protocolo (senão o servidor descarta o firmware inteiro).
func FuzzHPBIOSSettings(f *testing.F) {
	f.Add("Boot Mode", `\Advanced`, "UEFI", "UEFI\nLegacy", uint8(0), uint8(3), uint64(7))
	f.Add("Ownership Tag", "", strings.Repeat("ç", 300)+"\r\nfim", "", uint8(1), uint8(1), uint64(0))
	f.Add(" Nome\x7f", "\x00", "a", "a\n\nb\na", uint8(2), uint8(70), uint64(1<<63))
	kinds := []string{protocol.BIOSKindEnum, protocol.BIOSKindString, protocol.BIOSKindInteger, protocol.BIOSKindList}
	f.Fuzz(func(t *testing.T, name, path, value, possible string, kind, copies uint8, n uint64) {
		var rows []hpSettingRow
		for i := range int(copies%80) + 1 {
			var pv []any
			for p := range strings.SplitSeq(possible, "\n") {
				pv = append(pv, p, p+"!")
			}
			nm := name
			if i%2 == 1 {
				nm += strings.Repeat("x", i)
			}
			rows = append(rows, hpSettingRow{Kind: kinds[int(kind)%len(kinds)], Row: map[string]any{
				"Name": nm, "Path": path, "CurrentValue": value, "Value": value, "PossibleValues": pv, "IntegerValue": n, "IsReadOnly": uint32(i % 2),
			}})
		}
		out := hpBIOSSettings(rows)
		fw := protocol.Firmware{Interface: protocol.FirmwareHP, Settings: out}
		if err := fw.Check(); err != nil {
			t.Fatalf("hpBIOSSettings deixou passar o que a conferência recusa: %v\n%+v", err, out)
		}
	})
}
