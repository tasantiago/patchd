package hoststate

import (
	"bytes"
	"testing"
)

// FuzzMontagens: idem, para os discos montados.
func FuzzMontagens(f *testing.F) {
	f.Add([]byte("/dev/sda1 /mnt/a\\040b ext4 rw 0 0\n"))
	f.Fuzz(func(t *testing.T, b []byte) {
		_, _ = parseMounts(bytes.NewReader(b))
	})
}
