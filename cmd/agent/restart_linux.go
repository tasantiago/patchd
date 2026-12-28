package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/linuxrestart"
	"github.com/tasantiago/patchd/internal/platform"
)

const shutdownPath = "/usr/sbin/shutdown"

// linuxRestarter: o que marca é o mesmo que cancela, porque o aviso na tela acompanha o reinício.
var linuxRestarter = &linuxrestart.Restarter{Now: time.Now, Tell: tellOnScreen, Log: slog.Warn,
	Scheduled: func() bool { _, err := os.Stat(linuxrestart.ScheduledFile); return err == nil }}

// tellOnScreen mostra um recado a quem está na área de trabalho, sem esperar que o fechem.
func tellOnScreen(ctx context.Context, title, text string) (string, error) {
	screen := askscreen.New()
	screen.Run = platform.ExecRunner{Timeout: askscreen.TellFor + time.Minute} // a janela fica até fecharem
	return screen.Tell(ctx, title, text)
}

// newRestart: o reinício do job reboot (Aula 8.6), com o aviso na tela (docs/linux.md).
func newRestart(run platform.Runner) func(ctx context.Context, jobID int64, delay time.Duration) error {
	linuxRestarter.Run = run
	return linuxRestarter.Schedule
}

// newRestartInto agenda o reinício que para na tela da BIOS. Quem deixa o recado à placa é o systemd-logind, e ele diz se ela aceita: só em UEFI, com
// o suporte dela. nil: esta máquina não tem como.
func newRestartInto(ctx context.Context, run platform.Runner) (into func(ctx context.Context, jobID int64, delay time.Duration, screen string) error, stayOut func(ctx context.Context, screen string) error) {
	if !linuxrestart.CanOpenBIOS(ctx, run) {
		return nil, nil
	}
	linuxRestarter.Run = run
	return linuxRestarter.ScheduleInto, linuxRestarter.StayOut
}

// newAbortRestart cancela o reinício agendado (Aula 17.6): um reinício pedido para mais cedo toma o lugar do que já estava marcado.
func newAbortRestart(platform.Runner) func(ctx context.Context) error { return linuxRestarter.Abort }

// newShutdown agenda o desligar do job desligar (Aula 22.3), em jobs.ShutdownDelay, pelo
// shutdown do systemd. O agente só chama sem ninguém conectado.
func newShutdown(run platform.Runner) func(ctx context.Context, jobID int64) error {
	return func(ctx context.Context, jobID int64) error {
		msg := fmt.Sprintf("patchd (job %d): desligando a máquina que o patchd ligou pela rede para atualizar.", jobID)
		_, err := run.Run(ctx, shutdownPath, "-h", fmt.Sprintf("+%d", int(jobs.ShutdownDelay/time.Minute)), msg)
		return err
	}
}
