//go:build !windows && !darwin

package main

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/platform"
)

// newThirdParty: no Linux o patchd não leva instalador de ninguém (os programas vêm dos
// repositórios: newProgramAdder). nil faz o agente recusar o job, dizendo por quê.
func newThirdParty(*agent.Client, string, []string) func(ctx context.Context, jobID int64, p jobs.ThirdPartyParams) (string, error) {
	return nil
}

// programOpen: sem job de terceiros, não há programa aberto a vigiar.
func programOpen([]string) (bool, error) { return false, platform.ErrNoProcessList }

// newUninstall: no Linux, o pacote sai pelo apt ou pelo rpm, só ele (internal/patch,
// PackageRemover). 40 min: o apt pode esperar outro apt (o lock) e rodar os scripts do pacote.
func newUninstall(string) func(ctx context.Context, jobID int64, p jobs.UninstallParams) (string, error) {
	return patch.NewPackageRemover(platform.ExecRunner{Timeout: 40 * time.Minute}).Remove
}

// newProgramAdder: no Linux, o programa novo vem dos repositórios que o computador já tem (internal/patch, ProgramAdder).
func newProgramAdder() func(ctx context.Context, jobID int64, p jobs.InstallParams) (string, error) {
	return patch.NewProgramAdder(platform.ExecRunner{Timeout: 40 * time.Minute}).Add
}
