package main

import (
	"context"
	"fmt"
	"os/exec"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
)

// macShutdown agenda o desligar do job desligar (Aula 22.3) no macOS, em jobs.ShutdownDelay,
// pelo /sbin/shutdown. Fora do restart_darwin.go para o teste rodar em qualquer sistema.
func macShutdown(start func(ctx context.Context, name string, args ...string) error) func(ctx context.Context, jobID int64) error {
	return func(ctx context.Context, jobID int64) error {
		msg := fmt.Sprintf("patchd (job %d): desligando a máquina que o patchd ligou pela rede para atualizar.", jobID)
		return start(ctx, "/sbin/shutdown", "-h", fmt.Sprintf("+%d", int(jobs.ShutdownDelay/time.Minute)), msg)
	}
}

// startDetached roda o comando sem ligar a saída dele ao agente (vai para /dev/null) e espera
// só o processo que iniciou. O shutdown do macOS com hora marcada se desdobra: o pai sai na hora
// e o filho (em sessão própria) espera até desligar; com a saída num cano, o agente esperaria
// o filho, e o resultado do job ("desligando em 2 min") não sairia antes de a máquina desligar.
func startDetached(ctx context.Context, name string, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- caminho fixo; argumentos do agente
	cmd.Stdin, cmd.Stdout, cmd.Stderr = nil, nil, nil
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}
