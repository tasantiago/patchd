package tempadmin

import "github.com/tasantiago/patchd/internal/platform"

// New monta o guardião.
func New(dir string, warn func(string, ...any)) *Keeper {
	return newKeeper(macAdmins{run: platform.ExecRunner{}}, dir, warn)
}
