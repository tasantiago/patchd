package sound

import (
	"testing"
)

// FuzzFerramentasDeSom: a saída do wpctl e do osascript, estragada, não derruba o agente.
func FuzzFerramentasDeSom(f *testing.F) {
	f.Add([]byte("Volume: 0.45 [MUTED]"))
	f.Add([]byte("output volume:50, input volume:75, alert volume:100, output muted:false"))
	f.Add([]byte(" ├─ Sinks:\n │  *   46. Alto-falante [vol: 0.40]\n │      47. HDMI [vol: 1.00]\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := string(b)
		if v := parseVolume(s); v < -1 || v > 1000 {
			t.Fatalf("volume %d: %q", v, s)
		}
		_ = parseWpctl(s)
		_ = parseNode(s)
		_ = otherSinks(s)
		_, _, _, _ = parseVolumeSettings(s)
	})
}
