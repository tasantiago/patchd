package tempadmin

import (
	"context"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
)

// New: nil num Linux sem o sudo.
func New(dir string, warn func(string, ...any)) *Keeper {
	if _, err := os.Stat(sudoPath); err != nil {
		return nil
	}
	run := platform.OutsideRunner{Timeout: time.Minute}
	return newKeeper(linuxAdmins{run: run, system: func(op string, args ...string) error {
		self, err := os.Executable()
		if err == nil {
			_, err = run.Run(context.Background(), self, append([]string{SystemArg, op}, args...)...)
		}
		return err
	}}, dir, warn)
}
