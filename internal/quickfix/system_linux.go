package quickfix

import (
	"os"

	"golang.org/x/sys/unix"

	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/platform"
)

func newSystem() system { return linuxSystem{} }

func packageReader(run platform.Runner) func() *pkgstate.Reader {
	return func() *pkgstate.Reader {
		manager, _, err := inventory.DetectPackageManager(os.ReadFile)
		if err != nil || manager == "" {
			return nil
		}
		return pkgstate.New(run, manager)
	}
}

// systemFull: menos de 200 MB onde os pacotes são instalados (/usr) ou guardados (/var).
func systemFull() bool {
	for _, p := range []string{"/usr", "/var"} {
		var s unix.Statfs_t
		if unix.Statfs(p, &s) == nil && s.Bavail*uint64(s.Bsize) < 200<<20 { // #nosec G115 -- o tamanho do bloco é positivo
			return true
		}
	}
	return false
}
