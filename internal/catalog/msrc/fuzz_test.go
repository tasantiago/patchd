package msrc

import (
	"bytes"
	"testing"
)

// FuzzCatalogo: um catálogo baixado pela metade ou trocado no caminho não derruba o servidor.
func FuzzCatalogo(f *testing.F) {
	f.Add([]byte("{\"value\":[{\"ID\":\"2026-Jan\"}]}"))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := func() *bytes.Reader { return bytes.NewReader(b) }
		_, _ = ParseUpdates(r())
		_, _ = Parse(r())
	})
}
