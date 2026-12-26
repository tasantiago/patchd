package pkgstate

import (
	"testing"
)

// FuzzEstadoDosPacotes: a saída do dpkg, do apt e do rpm, estragada, não derruba o agente.
func FuzzEstadoDosPacotes(f *testing.F) {
	f.Add([]byte("iU  curl 8.5\nii  linux-image-6.8.0-1-generic 6.8\n"))
	f.Add([]byte("The following packages have unmet dependencies:\n a : Depends: b but it is not installed\n"))
	f.Add([]byte("kernel-core 6.12-1.fc42\nkernel-core 6.13-1.fc42\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := string(b)
		_, _ = parseDpkg(s)
		_ = parseUnmet(s)
		_, _ = parseRPM(s)
		_ = parseUnsatisfied(s)
	})
}
