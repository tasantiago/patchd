//go:build !windows

package platform

import (
	"os"
	"path/filepath"
)

// renameDurable: a troca do nome também vai para o disco (é um dado da pasta).
func renameDurable(from, to string) error {
	if err := os.Rename(from, to); err != nil {
		return err
	}
	d, err := os.Open(filepath.Dir(to))
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
