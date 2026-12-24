//go:build !linux

package quickfix

import (
	"github.com/tasantiago/patchd/internal/pkgstate"
	"github.com/tasantiago/patchd/internal/platform"
)

func packageReader(platform.Runner) func() *pkgstate.Reader { return nil }

func systemFull() bool { return false }
