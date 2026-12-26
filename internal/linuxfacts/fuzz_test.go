package linuxfacts

import (
	"testing"
)

// FuzzArquivosDoSistema: um arquivo do sistema estragado não derruba o agente.
func FuzzArquivosDoSistema(f *testing.F) {
	f.Add([]byte("version,codename,series,created,release,eol\n24.04 LTS,Noble,noble,2023-10-26,2024-04-25,2029-05-31,2034-04-25\n"))
	f.Add([]byte("[main]\nk = \"v\"\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := string(b)
		_, _ = distroInfo(s, "noble")
		_ = keyValues(s)
		_ = iniValue(s, "main", "k")
	})
}
