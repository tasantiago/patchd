package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/tasantiago/patchd/internal/bioswrite"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/uefiboot"
)

type (
	intoFunc func(ctx context.Context, jobID int64, delay time.Duration, screen string) error
	outFunc  func(ctx context.Context, screen string) error
	// whyFunc marca um reinício com aviso; why completa a frase que a pessoa lê.
	whyFunc func(ctx context.Context, jobID int64, delay time.Duration, why string) error
)

// bootControl é a inicialização da placa nas mãos do agente (docs/bios-inicializacao.md): a ordem, e por onde iniciar só na próxima vez.
type bootControl struct {
	vars      uefiboot.Vars
	bitlocker bioswrite.BitLocker // nil: o sistema não tem
	logger    *slog.Logger
}

// newBootControl: nil quando a placa não mostra a ordem (modo antigo, ou o sistema não deixa ler).
func newBootControl(logger *slog.Logger) *bootControl {
	v, err := uefiboot.System()
	if err != nil {
		return nil
	}
	if c, err := uefiboot.Read(v); err != nil || c == nil {
		return nil
	}
	return &bootControl{vars: v, bitlocker: systemBitLocker(), logger: logger}
}

// Order atende o job bios_boot. Com o BitLocker ligado, a proteção fica suspensa por um reinício, como nas outras mudanças da BIOS: o que a placa mede
// na partida pode mudar, e o Windows pediria a chave de recuperação.
func (b *bootControl) Order(ctx context.Context, jobID int64, p jobs.BIOSBootParams) (string, error) {
	suspended, touched := false, false
	now, changed, err := uefiboot.SetOrder(b.vars, p.Order, p.First, func() error {
		touched = true
		if b.bitlocker == nil {
			return nil
		}
		on, err := b.bitlocker.Protected(ctx)
		if err != nil {
			return fmt.Errorf("%w: não deu para saber se o BitLocker está ligado: %w", jobs.ErrRefused, err)
		}
		if !on {
			return nil
		}
		if err := b.bitlocker.SuspendOneReboot(ctx); err != nil {
			return fmt.Errorf("%w: o BitLocker não aceitou a suspensão por um reinício: %w", jobs.ErrRefused, err)
		}
		suspended = true
		return nil
	})
	switch {
	case err != nil:
		if suspended && !changed { // nada foi gravado: a proteção volta já
			if rerr := b.bitlocker.Resume(context.WithoutCancel(ctx)); rerr != nil {
				b.logger.Error("o BitLocker continua suspenso até o próximo reinício", "job_id", jobID, "error", rerr)
			}
		}
		if !touched && !errors.Is(err, jobs.ErrRefused) {
			err = fmt.Errorf("%w: %w", jobs.ErrRefused, err)
		}
		return "", err
	case !changed:
		return "já estava nesta ordem: " + uefiboot.Names(now), nil
	}
	detail := "ordem gravada: " + uefiboot.Names(now)
	if suspended {
		detail += "; BitLocker suspenso até o próximo reinício"
	}
	return detail, nil
}

// wrap soma "iniciar só desta vez por" ao reinício que para numa tela. into e out podem ser nil: a placa mostra a ordem, mas não abre a BIOS a pedido.
func (b *bootControl) wrap(restart whyFunc, into intoFunc, out outFunc) (intoFunc, outFunc) {
	return func(ctx context.Context, jobID int64, delay time.Duration, screen string) error {
			target, next := jobs.BootTarget(screen)
			if !next {
				if into == nil {
					return fmt.Errorf("%w: a placa deste computador não abre a tela da BIOS a pedido", jobs.ErrRefused)
				}
				return into(ctx, jobID, delay, screen)
			}
			e, err := uefiboot.SetNext(b.vars, target)
			if err != nil {
				return errors.Join(fmt.Errorf("%w: %w", jobs.ErrRefused, err), uefiboot.ClearNext(b.vars))
			}
			if err := restart(ctx, jobID, delay, "e iniciar uma vez por: "+uefiboot.KindLabel(e.Kind)+", para o atendimento da TI"); err != nil {
				return errors.Join(err, uefiboot.ClearNext(b.vars)) // sem isso, o próximo reinício, por outro motivo, iniciaria por ali
			}
			return nil
		}, func(ctx context.Context, screen string) error {
			if _, next := jobs.BootTarget(screen); next {
				return uefiboot.ClearNext(b.vars)
			}
			if out == nil {
				return nil
			}
			return out(ctx, screen)
		}
}
