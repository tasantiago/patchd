package osv

import (
	"bytes"
	"testing"
)

// FuzzCatalogo: um catálogo baixado pela metade ou trocado no caminho não derruba o servidor.
func FuzzCatalogo(f *testing.F) {
	f.Add([]byte("{\"id\":\"UBUNTU-CVE-2026-1\",\"modified\":\"2026-01-01T00:00:00Z\"}"))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := func() *bytes.Reader { return bytes.NewReader(b) }
		_, _ = Parse(r())
		_, _ = ParseModifiedIDs(r(), "UBUNTU-")
	})
}
