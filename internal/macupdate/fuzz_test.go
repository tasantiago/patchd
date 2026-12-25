package macupdate

import (
	"testing"
)

// FuzzFerramentasDoMac: a saída das ferramentas do Mac, cortada ou estragada, não derruba o agente.
func FuzzFerramentasDoMac(f *testing.F) {
	f.Add([]byte("Now drawing from 'Battery Power'\n -InternalBattery-0 (id=1)\t83%; discharging; 4:10 remaining present: true\n"))
	f.Add([]byte("Enrolled via DEP: No\nMDM enrollment: Yes (User Approved)\n"))
	f.Add([]byte("{\"SPHardwareDataType\":[{\"activation_lock_status\":\"activation_lock_enabled\"}]}"))
	f.Add([]byte("a\rb\r\nc"))
	f.Add([]byte("\r   ")) // linha só com espaços: derrubava o agente
	f.Fuzz(func(t *testing.T, b []byte) {
		s := string(b)
		if _, charge, ok := parseBattery(s); ok && (charge < 0 || charge > 100) {
			t.Fatalf("bateria com %d%%: %q", charge, s)
		}
		_ = parseOwners(s)
		_ = parseAuto(s)
		_ = parseEnrollment(s)
		_ = parseActivationLock(b)
		for _, eof := range []bool{false, true} {
			if n, _, _ := splitLines(b, eof); n < 0 || n > len(b) {
				t.Fatalf("avanço %d de %d", n, len(b))
			}
		}
	})
}
