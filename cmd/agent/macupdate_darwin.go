package main

import (
	"context"
	"log/slog"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/macupdate"
)

// newMacUpdate: quem cuida, no Mac, da atualização da Apple encomendada (docs/macos.md).
func newMacUpdate(dataDir string, logger *slog.Logger) *macupdate.Keeper {
	k := macupdate.New(dataDir)
	k.Log = logger.Info
	k.Users = hoststate.LoggedUsers
	k.Boot = func(context.Context) (time.Time, error) {
		tv, err := unix.SysctlTimeval("kern.boottime")
		if err != nil {
			return time.Time{}, err
		}
		return time.Unix(tv.Unix()), nil
	}
	k.Free = func() (int64, error) {
		var st syscall.Statfs_t
		if err := syscall.Statfs("/", &st); err != nil {
			return 0, err
		}
		return int64(st.Bavail) * int64(st.Bsize), nil // #nosec G115 -- o tamanho de um disco cabe num int64
	}
	return k
}
