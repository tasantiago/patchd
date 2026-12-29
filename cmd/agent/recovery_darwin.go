package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/recovery"
)

const (
	recoveryLabel     = "io.github.tasantiago.patchd.recovery"
	recoveryPlistPath = "/Library/LaunchDaemons/" + recoveryLabel + ".plist"
)

func recoveryLog(dataDir string, _ io.Writer) (io.Writer, func(), error) {
	return rotatingLogAs(dataDir, "recovery.log")
}

func recoveryFiles(args []string) map[string]string {
	return map[string]string{recoveryPlistPath: recoveryPlist(recoveryLabel, recoveryBinary, args)}
}

func recoveryState(args []string) (exists, current bool, err error) {
	exists, current, err = sameFiles(recoveryFiles(args))
	if err != nil || !current {
		return exists, false, err
	}
	same, err := sameExecutable(recoveryBinary)
	return true, same && runTool(launchctlPath, "print", "system/"+recoveryLabel) == nil, err
}

func installRecovery(args []string) error {
	if err := copyBinary(recoveryBinary); err != nil {
		return err
	}
	if err := unloadRecovery(); err != nil {
		return err
	}
	for path, data := range recoveryFiles(args) {
		if err := writeRootFile(path, []byte(data), 0o644); err != nil {
			return err
		}
	}
	return runTool(launchctlPath, "bootstrap", "system", recoveryPlistPath)
}

func installRecoveryHere(args []string) error { return installRecovery(args) }

func unloadRecovery() error {
	if runTool(launchctlPath, "print", "system/"+recoveryLabel) != nil {
		return nil
	}
	return runTool(launchctlPath, "bootout", "system/"+recoveryLabel)
}

func removeRecovery() error {
	if err := unloadRecovery(); err != nil {
		slog.Warn("descarregar a recuperação do agente", "error", err)
	}
	if err := removeIfExists(recoveryPlistPath); err != nil {
		return err
	}
	return removeIfExists(recoveryBinary)
}

func removeRecoveryHere() error { return removeRecovery() }

type darwinRecovery struct {
	args    []string
	dataDir string
}

func newRecoveryHost(cfg agentConfig, args []string) recovery.Host {
	return darwinRecovery{args, cfg.DataDir}
}

func (h darwinRecovery) Look(ctx context.Context) (recovery.Service, error) {
	run := platform.ExecRunner{Timeout: time.Minute}
	program, err := programInPlace(installedBinary)
	if err != nil {
		return recovery.Service{}, err
	}
	s := recovery.Service{Program: program}
	_, err = os.Stat(plistPath)
	s.Installed = err == nil
	off, err := run.Run(ctx, launchctlPath, "print-disabled", "system")
	if err != nil {
		return s, err
	}
	s.Enabled = !launchdDisabled(string(off), launchdLabel)
	out, err := run.Run(ctx, launchctlPath, "print", "system/"+launchdLabel)
	s.Running = err == nil && strings.Contains(string(out), "state = running")
	return s, nil
}

func (h darwinRecovery) PutProgram(context.Context) error { return copyBinary(installedBinary) }
func (h darwinRecovery) Version(context.Context) string   { return installedVersion() }
func (h darwinRecovery) Create(ctx context.Context) error {
	if err := h.Enable(ctx); err != nil {
		return err
	}
	return writeRootFile(plistPath, []byte(launchdPlist(installedBinary, h.args, h.dataDir)), 0o644)
}
func (h darwinRecovery) Enable(context.Context) error {
	return runTool(launchctlPath, "enable", "system/"+launchdLabel)
}
func (h darwinRecovery) Start(context.Context) error { return serviceStart() }
func (h darwinRecovery) Kill(context.Context) error {
	if runTool(launchctlPath, "print", "system/"+launchdLabel) != nil {
		return nil // nem carregado
	}
	_ = runTool(launchctlPath, "kill", "SIGKILL", "system/"+launchdLabel) // sem processo, ele reclama
	return nil
}
func (h darwinRecovery) Why(context.Context, time.Time) string { return "" }
