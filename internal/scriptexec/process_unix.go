//go:build linux || darwin

package scriptexec

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/tasantiago/patchd/internal/jobs"
)

// stop encerra o que roda fora do processo que o agente abriu (a unidade do systemd).
func runProcess(_ context.Context, cmd *exec.Cmd, stop func() bool) error {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		stop()
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("%w: %v", jobs.ErrNotStarted, err)
	}
	// Também recolhe filhos deixados pelo script ao sair. Pacotes devem aguardar
	// seus instaladores, em vez de deixá-los usando a pasta que será removida.
	defer func() { _ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }()
	return cmd.Wait()
}
