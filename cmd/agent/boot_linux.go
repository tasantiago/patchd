package main

import (
	"github.com/tasantiago/patchd/internal/bioswrite"
	"github.com/tasantiago/patchd/internal/platform"
)

func systemBitLocker() bioswrite.BitLocker { return nil }

// newRestartWhy marca o reinício com o motivo que a pessoa lê.
func newRestartWhy(run platform.Runner) whyFunc {
	linuxRestarter.Run = run
	return linuxRestarter.ScheduleWhy
}
