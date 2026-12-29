// Package linuxrestart reinicia um Linux quando a TI ou a pessoa pede (job reboot). O shutdown do systemd guarda a hora, que sobrevive ao agente,
// e avisa os terminais; a área de trabalho não mostra esse aviso, e quem está nela perderia o que não salvou. Aqui a pessoa é avisada na tela, na
// hora do pedido e outra vez cinco minutos antes (docs/linux.md).
package linuxrestart

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/platform"
)

const (
	shutdownPath = "/usr/sbin/shutdown"
	// ScheduledFile existe enquanto há um reinício marcado.
	ScheduledFile = "/run/systemd/shutdown/scheduled"
	// secondNotice: quanto antes da hora o aviso volta, se o primeiro foi há mais que o dobro disto.
	secondNotice = 5 * time.Minute
)

// Title: o título da janela do aviso.
const Title = "Este computador vai reiniciar"

// Restarter marca, avisa e cancela o reinício. Os campos são injetáveis nos testes.
type Restarter struct {
	Run platform.Runner
	// Tell mostra o recado na tela, sem esperar que o fechem.
	Tell func(ctx context.Context, title, text string) (string, error)
	Now  func() time.Time
	// Sleep espera d; falso se ctx acabou antes. nil: o relógio de verdade.
	Sleep func(ctx context.Context, d time.Duration) bool
	// Scheduled: o reinício continua marcado; um administrador pode cancelá-lo com "shutdown -c".
	Scheduled func() bool
	Log       func(msg string, args ...any)
	// Spawn acompanha o reinício em segundo plano. nil: uma goroutine.
	Spawn func(f func())

	mu     sync.Mutex
	cancel context.CancelFunc
}

func sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Schedule marca o reinício para daqui a delay. O texto é do agente: o servidor só manda o prazo.
func (r *Restarter) Schedule(ctx context.Context, jobID int64, delay time.Duration) error {
	return r.schedule(ctx, jobID, delay, forUpdates)
}

// ScheduleWhy marca o reinício com outro motivo.
func (r *Restarter) ScheduleWhy(ctx context.Context, jobID int64, delay time.Duration, why string) error {
	return r.schedule(ctx, jobID, delay, why)
}

// O motivo, como a pessoa o lê.
const (
	forUpdates = "para concluir atualizações"
	forBIOS    = "e parar na tela da BIOS, para o atendimento da TI"
)

func (r *Restarter) schedule(ctx context.Context, jobID int64, delay time.Duration, why string) error {
	minutes := int(delay / time.Minute)
	at := r.Now().Add(time.Duration(minutes) * time.Minute)
	msg := fmt.Sprintf("patchd (job %d): esta máquina vai reiniciar em %d minuto(s) %s. Salve seu trabalho.", jobID, minutes, why)
	if _, err := r.Run.Run(ctx, shutdownPath, "-r", fmt.Sprintf("+%d", minutes), msg); err != nil {
		return err
	}
	// O acompanhamento dura mais que o ciclo que recebeu o job.
	fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.cancel = cancel
	r.mu.Unlock()
	spawn := r.Spawn
	if spawn == nil {
		spawn = func(f func()) { go f() }
	}
	spawn(func() { r.follow(fctx, at, why) })
	return nil
}

// Abort cancela o reinício marcado.
func (r *Restarter) Abort(ctx context.Context) error {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.mu.Unlock()
	_, err := r.Run.Run(ctx, shutdownPath, "-c")
	return err
}

// Notice: o recado, com a hora.
func Notice(now, at time.Time, why string) string {
	left := int((at.Sub(now) + 30*time.Second) / time.Minute)
	when := fmt.Sprintf("às %s, em %d minutos", at.Local().Format("15:04"), left)
	if left <= 1 {
		when = "em 1 minuto"
	}
	return "Este computador vai reiniciar " + when + ", " + why + ".\n\nSalve agora o que estiver aberto: o que não for salvo se perde."
}

func (r *Restarter) follow(ctx context.Context, at time.Time, why string) {
	r.tell(ctx, Notice(r.Now(), at, why))
	left := at.Sub(r.Now())
	wait := r.Sleep
	if wait == nil {
		wait = sleep
	}
	if left <= 2*secondNotice || !wait(ctx, left-secondNotice) || !r.Scheduled() {
		return
	}
	r.tell(ctx, Notice(r.Now(), at, why))
}

func (r *Restarter) tell(ctx context.Context, text string) {
	if _, err := r.Tell(ctx, Title, text); err != nil && !errors.Is(err, askscreen.ErrNoUser) && ctx.Err() == nil {
		r.Log("reinício: o aviso não apareceu na tela", "error", err)
	}
}
