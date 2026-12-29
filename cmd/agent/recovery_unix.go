//go:build linux || darwin

package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"time"
)

// recoveryBinary: ao lado do agente, com o mesmo cuidado (root, 0755).
const recoveryBinary = "/usr/local/sbin/" + recoveryName

// recoveryEvery é o do temporizador do sistema.
const recoveryEvery = 5 * time.Minute

// recoveryLoop: o temporizador do sistema chama de novo; aqui é uma olhada só.
func recoveryLoop(logger *slog.Logger, cfg agentConfig, args []string) int {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	if err := recoveryStep(ctx, newKeeper(cfg, args, logger, recoveryEvery), cfg, logger); err != nil {
		logger.Error("recuperação do agente", "erro", err)
		return exitRuntime
	}
	return exitOK
}

// programInPlace: um arquivo comum, com conteúdo.
func programInPlace(path string) (bool, error) {
	fi, err := os.Stat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil && fi.Mode().IsRegular() && fi.Size() > 0, err
}

// sameFiles diz se cada arquivo existe com o conteúdo que devia ter, e se algum existe.
func sameFiles(want map[string]string) (any, all bool, err error) {
	all = true
	for path, data := range want {
		b, err := os.ReadFile(path) // #nosec G304 -- os arquivos do próprio agente no sistema
		switch {
		case errors.Is(err, fs.ErrNotExist):
			all = false
		case err != nil:
			return false, false, err
		default:
			any, all = true, all && string(b) == data
		}
	}
	return any, all, nil
}

// recoveryPath é onde fica a cópia guardada do agente.
func recoveryPath() string { return recoveryBinary }
