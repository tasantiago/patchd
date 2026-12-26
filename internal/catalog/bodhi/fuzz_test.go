package bodhi

import (
	"bytes"
	"testing"
)

// FuzzCatalogo: um catálogo baixado pela metade ou trocado no caminho não derruba o servidor.
func FuzzCatalogo(f *testing.F) {
	f.Add([]byte("{\"updates\":[{\"alias\":\"FEDORA-1\",\"date_stable\":\"2026-01-01 00:00:00\"}],\"page\":1,\"pages\":1}"))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := func() *bytes.Reader { return bytes.NewReader(b) }
		_, _ = ParseReleases(r())
		_, _ = ParseUpdates(r())
	})
}
