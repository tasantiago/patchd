package kev

import (
	"bytes"
	"testing"
)

// FuzzCatalogo: um catálogo baixado pela metade ou trocado no caminho não derruba o servidor.
func FuzzCatalogo(f *testing.F) {
	f.Add([]byte("{\"catalogVersion\":\"1\",\"vulnerabilities\":[{\"cveID\":\"CVE-2026-1\",\"dateAdded\":\"2026-01-01\"}]}"))
	f.Add([]byte("{}"))
	f.Fuzz(func(t *testing.T, b []byte) {
		r := func() *bytes.Reader { return bytes.NewReader(b) }
		_, _ = Parse(r())
	})
}
