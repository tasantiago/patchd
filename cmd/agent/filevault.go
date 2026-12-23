package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"runtime"

	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/filevault"
	"github.com/tasantiago/patchd/internal/platform"
)

const fileVaultUsage = `uso: sudo patchd-agent filevault [-data-dir PASTA]

Faz uma chave de recuperação nova para o disco deste Mac e a entrega à guarda da TI. O painel precisa ter pedido antes
(Segurança › FileVault › Guardar a chave). A chave que você tenha anotado deixa de valer.
`

// runFileVault: patchd-agent filevault: alguém neste Mac autoriza a chave nova, com a conta que abre o disco.
func runFileVault(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("filevault", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, fileVaultUsage) }
	dir := fs.String("data-dir", config.String(look, "PATCHD_DATA_DIR", platform.DataDir()), "pasta de dados do agente")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitConfig
	}
	if runtime.GOOS != "darwin" {
		fmt.Fprintln(stderr, "patchd-agent: o FileVault só existe no Mac")
		return exitConfig
	}
	if !requireAdmin(stderr) {
		return exitRuntime
	}
	fmt.Fprintln(stdout, "O macOS vai pedir, em inglês, o nome curto e a senha de uma conta que abre o disco deste Mac. O patchd não vê a senha.")
	if err := filevault.Terminal(context.Background(), *dir); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: nada mudou: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintln(stdout, "Pronto: a chave nova vai para a guarda da TI em cerca de um minuto. A que você tenha anotado não vale mais.")
	return exitOK
}
