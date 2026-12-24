package main

import (
	"context"
	"fmt"
	"io"
	"runtime"

	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/tempadmin"
)

// runTempAdminFiles: "patchd-agent admin-tempo-sistema dar 1001 ana 1766590200". Só o serviço do Linux o chama, para escrever as regras do
// administrador por tempo limitado (docs/admin-temporario.md) fora das proteções dele.
func runTempAdminFiles(args []string, stderr io.Writer) int {
	if runtime.GOOS != "linux" {
		fmt.Fprintln(stderr, "patchd-agent: uso interno do serviço do Linux")
		return exitConfig
	}
	if err := (tempadmin.Sudo{Root: "/", Run: platform.ExecRunner{}}).SystemCommand(context.Background(), args); err != nil {
		fmt.Fprintln(stderr, err)
		return exitRuntime
	}
	return exitOK
}
