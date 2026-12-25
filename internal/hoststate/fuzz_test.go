package hoststate

import (
	"testing"
)

// FuzzEstadoDoComputador: sessões e discos lidos de um arquivo estragado não derrubam o agente.
func FuzzEstadoDoComputador(f *testing.F) {
	f.Add([]byte("UID=1000\nUSER=ana.souza\nACTIVE=1\nCLASS=user\nTYPE=x11\n"))
	f.Add([]byte("ana.souza console Dec 25 10:00\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = logindSession(string(b))
		_ = parseUtmp(b)
		_ = parseWho(string(b))
		for _, off := range []int{-1, 0, 8, len(b), 1 << 30} {
			_ = descString(b, off)
		}
	})
}
