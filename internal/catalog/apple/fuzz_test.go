package apple

import (
	"bytes"
	"testing"
)

// FuzzCatalogo: um catálogo baixado pela metade ou trocado no caminho não derruba o servidor.
func FuzzCatalogo(f *testing.F) {
	f.Add([]byte("{\"PublicAssetSets\":{\"macOS\":[{\"ProductVersion\":\"15.2\",\"Build\":\"X\",\"PostingDate\":\"2026-01-01\"}]}}"))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := func() *bytes.Reader { return bytes.NewReader(b) }
		_, _ = ParseGDMF(r())
		_, _ = ParseSOFA(r())
	})
}
