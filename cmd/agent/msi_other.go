//go:build !windows

package main

import "log/slog"

// fromInstaller: só o Windows tem o .msi; o .pkg, o .deb e o .rpm chamam o install.
func fromInstaller(*slog.Logger, *agentConfig, *[]string, []string) func(error) { return nil }
