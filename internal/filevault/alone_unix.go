//go:build !windows

package filevault

import (
	"os/exec"
	"syscall"
)

// alone põe o comando num grupo próprio: o launchd, ao parar o agente, mata o grupo dele.
func alone(cmd *exec.Cmd) { cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true} }
