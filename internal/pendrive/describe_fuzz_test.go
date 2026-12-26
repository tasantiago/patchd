package pendrive

import (
	"testing"
)

// FuzzDescricaoDoDisco: a descrição que o próprio pen drive dá de si não derruba o agente.
func FuzzDescricaoDoDisco(f *testing.F) {
	f.Add([]byte("\x28\x00\x00\x00\x40\x00\x00\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = describe(b)
	})
}
