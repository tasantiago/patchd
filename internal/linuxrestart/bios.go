package linuxrestart

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/platform"
)

// O pedido de abrir a tela da BIOS na próxima partida é um recado gravado na placa (UEFI). Quem o grava é o systemd-logind, com o mesmo cuidado do
// "systemctl reboot --firmware-setup"; aqui o reinício tem prazo, e por isso o recado e o shutdown vão separados.
const busctl = "/usr/bin/busctl"

func logind(ctx context.Context, run platform.Runner, method string, args ...string) (string, error) {
	out, err := run.Run(ctx, busctl, append([]string{"--system", "--timeout=10", "call", "org.freedesktop.login1", "/org/freedesktop/login1", "org.freedesktop.login1.Manager", method}, args...)...)
	return strings.TrimSpace(string(out)), err
}

// CanOpenBIOS: a placa aceita o recado, segundo o logind.
func CanOpenBIOS(ctx context.Context, run platform.Runner) bool {
	out, err := logind(ctx, run, "CanRebootToFirmwareSetup")
	return err == nil && out == `s "yes"`
}

// ScheduleInto marca o reinício que para na tela da BIOS.
func (r *Restarter) ScheduleInto(ctx context.Context, jobID int64, delay time.Duration, screen string) error {
	if screen != jobs.RebootIntoBIOS {
		return fmt.Errorf("%w: no Linux, o reinício só sabe parar na tela da BIOS", jobs.ErrRefused)
	}
	if _, err := logind(ctx, r.Run, "SetRebootToFirmwareSetup", "b", "true"); err != nil {
		return fmt.Errorf("a placa não aceitou o pedido de abrir a BIOS: %w", err)
	}
	if err := r.schedule(ctx, jobID, delay, forBIOS); err != nil {
		return errors.Join(err, r.StayOut(ctx, screen))
	}
	return nil
}

// StayOut apaga o recado: o reinício não vai mais acontecer.
func (r *Restarter) StayOut(ctx context.Context, _ string) error {
	_, err := logind(ctx, r.Run, "SetRebootToFirmwareSetup", "b", "false")
	return err
}
