package main

import (
	"context"
	"path/filepath"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/hoststate"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macinstall"
	"github.com/tasantiago/patchd/internal/macremove"
	"github.com/tasantiago/patchd/internal/macrestart"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
)

// newThirdParty liga o job thirdparty no macOS: o Installomator, que o servidor entrega preso
// pelo SHA-256 (internal/installomator), roda como root com o rótulo do programa. O script fica
// na pasta de dados do agente (só root) e a saída em logs/installomator-job-N.log.
func newThirdParty(client *agent.Client, dataDir string, _ []string) func(ctx context.Context, jobID int64, p jobs.ThirdPartyParams) (string, error) {
	run := platform.ExecRunner{Timeout: time.Minute}
	e := &macinstall.Executor{
		Download: client.Download,
		Dir:      filepath.Join(dataDir, "installomator"),
		LogDir:   filepath.Join(dataDir, "logs"),
		Shell:    "/bin/zsh",
		Closer:   &macinstall.Closer{Mac: macsession.Mac{Run: run, Users: hoststate.LoggedUsers}, Tell: macTell(), Sleep: macrestart.Sleep},
	}
	return e.Install
}

// programOpen: algum dos programas que adiaram a instalação continua aberto.
func programOpen(names []string) (bool, error) {
	return macinstall.Open(context.Background(), names, nil)
}

// newUninstall: no Mac, o aplicativo sai da pasta Aplicativos, com os serviços que eram só dele (docs/macos.md).
func newUninstall(string) func(ctx context.Context, jobID int64, p jobs.UninstallParams) (string, error) {
	run := platform.ExecRunner{Timeout: time.Minute}
	r := &macremove.Remover{Run: run, Mac: macsession.Mac{Run: run, Users: hoststate.LoggedUsers}, Tell: macTell(), Sleep: macrestart.Sleep, Root: "/"}
	return r.Remove
}

// newProgramAdder: instalar dos repositórios da distribuição é do Linux.
func newProgramAdder() func(ctx context.Context, jobID int64, p jobs.InstallParams) (string, error) {
	return nil
}
