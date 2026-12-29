package main

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/recovery"
)

const (
	recoveryUnitPath  = "/etc/systemd/system/" + recoveryName + ".service"
	recoveryTimerPath = "/etc/systemd/system/" + recoveryName + ".timer"
)

func recoveryLog(_ string, stderr io.Writer) (io.Writer, func(), error) {
	return stderr, func() {}, nil
}

func recoveryFiles(args []string) map[string]string {
	return map[string]string{recoveryUnitPath: recoveryUnit(recoveryBinary, args), recoveryTimerPath: recoveryTimer}
}

func recoveryState(args []string) (exists, current bool, err error) {
	exists, current, err = sameFiles(recoveryFiles(args))
	if err != nil || !current {
		return exists, false, err
	}
	same, err := sameExecutable(recoveryBinary)
	return true, same && runTool(systemctlPath(), "is-active", "--quiet", recoveryName+".timer") == nil, err
}

// installRecovery: o serviço do agente só lê o /usr e o /etc; escreve por fora das proteções.
func installRecovery(args []string) error {
	err := installRecoveryHere(args)
	if errors.Is(err, syscall.EROFS) {
		return outsideSelf(append([]string{"service", "recovery-on"}, args...)...)
	}
	return err
}

func outsideSelf(args ...string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	_, err = platform.OutsideRunner{Timeout: 2 * time.Minute}.Run(context.Background(), self, args...)
	return err
}

func installRecoveryHere(args []string) error {
	if err := copyBinary(recoveryBinary); err != nil {
		return err
	}
	for path, data := range recoveryFiles(args) {
		if err := writeRootFile(path, []byte(data), 0o644); err != nil {
			return err
		}
	}
	systemctl := systemctlPath()
	if err := runTool(systemctl, "daemon-reload"); err != nil {
		return err
	}
	if err := runTool(systemctl, "enable", "--now", recoveryName+".timer"); err != nil {
		return err
	}
	// Por fora do serviço, isto continua mesmo depois de o agente parar: se o desinstalaram no meio, ela não fica para trás.
	if missing(unitPath) && missing(installedBinary) {
		return removeRecoveryHere()
	}
	return nil
}

func missing(path string) bool {
	_, err := os.Lstat(path)
	return errors.Is(err, fs.ErrNotExist)
}

func removeRecovery() error {
	err := removeRecoveryHere()
	if errors.Is(err, syscall.EROFS) {
		return outsideSelf("service", "recovery-off")
	}
	return err
}

func removeRecoveryHere() error {
	systemctl := systemctlPath()
	if any, _, err := sameFiles(recoveryFiles(nil)); err != nil || !any {
		return errors.Join(err, removeIfExists(recoveryBinary))
	}
	err := removeIfExists(recoveryTimerPath) // o primeiro diz se dá para escrever aqui
	if err != nil {
		return err
	}
	stop := runTool(systemctl, "stop", recoveryName+".timer", recoveryName+".service")
	if runTool(systemctl, "is-active", "--quiet", recoveryName+".timer") != nil {
		stop = nil // o "stop" também reclama do que o systemd ainda não tinha lido
	}
	return errors.Join(stop, removeIfExists("/etc/systemd/system/timers.target.wants/"+recoveryName+".timer"), removeIfExists(recoveryUnitPath),
		removeIfExists(recoveryBinary), runTool(systemctl, "daemon-reload"))
}

type linuxRecovery struct{ args []string }

func newRecoveryHost(_ agentConfig, args []string) recovery.Host { return linuxRecovery{args} }

func (h linuxRecovery) show(ctx context.Context) (map[string]string, error) {
	out, err := platform.ExecRunner{Timeout: time.Minute}.Run(ctx, systemctlPath(), "show", serviceName+".service", "-p", "LoadState,ActiveState,SubState,UnitFileState,Result")
	return showProperties(string(out)), err
}

func (h linuxRecovery) Look(ctx context.Context) (recovery.Service, error) {
	p, err := h.show(ctx)
	if err != nil {
		return recovery.Service{}, err
	}
	program, err := programInPlace(installedBinary)
	if err != nil {
		return recovery.Service{}, err
	}
	_, err = os.Stat(unitPath)
	return systemdService(p, program, err == nil), nil
}

func (h linuxRecovery) PutProgram(context.Context) error { return copyBinary(installedBinary) }
func (h linuxRecovery) Version(context.Context) string   { return installedVersion() }
func (h linuxRecovery) Create(context.Context) error {
	if err := writeRootFile(unitPath, []byte(systemdUnit(installedBinary, h.args)), 0o644); err != nil {
		return err
	}
	return runTool(systemctlPath(), "daemon-reload")
}
func (h linuxRecovery) Enable(context.Context) error {
	return runTool(systemctlPath(), "enable", serviceName+".service")
}
func (h linuxRecovery) Start(context.Context) error { return serviceStart() }
func (h linuxRecovery) Kill(context.Context) error {
	return runTool(systemctlPath(), "kill", "--signal=SIGKILL", serviceName+".service")
}

func (h linuxRecovery) Why(ctx context.Context, _ time.Time) string {
	p, _ := h.show(ctx)
	return systemdWhy(p["Result"])
}
