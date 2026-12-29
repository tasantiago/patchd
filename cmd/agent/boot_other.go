//go:build !linux && !windows

package main

import (
	"github.com/tasantiago/patchd/internal/bioswrite"
	"github.com/tasantiago/patchd/internal/platform"
)

func systemBitLocker() bioswrite.BitLocker { return nil }

// newRestartWhy: fora do Windows e do Linux, a placa não mostra a ordem de inicialização.
func newRestartWhy(platform.Runner) whyFunc { return nil }
