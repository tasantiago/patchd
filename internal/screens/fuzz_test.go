package screens

import (
	"testing"
)

// FuzzTelas: o nome que o monitor diz de si e o relatório do sistema não derrubam o agente.
func FuzzTelas(f *testing.F) {
	f.Add([]byte("{\"SPDisplaysDataType\":[{\"spdisplays_ndrvs\":[{\"_name\":\"X\",\"spdisplays_main\":\"spdisplays_yes\"}]}]}"))
	f.Add([]byte("\x00\xff\xff\xff\xff\xff\xff\x00"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_ = edidName(b)
		_, _ = parseProfiler(b)
	})
}
