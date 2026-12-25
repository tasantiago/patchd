package sensor

import (
	"testing"
)

// FuzzCompartilhamentosDoUnix: um compartilhamento escrito por um usuário comum não derruba o agente.
func FuzzCompartilhamentosDoUnix(f *testing.F) {
	f.Add([]byte("path=/srv/x\nusershare_acl=Everyone:F\nguest_ok=y\n"))
	f.Add([]byte("/srv 192.0.2.0/24(rw,no_root_squash) *(ro)\n"))
	f.Add([]byte("name:\t\tX\npath:\t\t/Users/x\n\tsmb:\t{\n\t\tshared:\t1\n\t}\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		s := string(b)
		_, _ = parseUsershare(s, true)
		_ = parseExports(s)
		_ = parseSharingList(s)
		_ = maskSecrets(s)
	})
}
