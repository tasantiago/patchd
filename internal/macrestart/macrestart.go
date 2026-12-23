// Package macrestart reinicia um Mac a pedido da TI (docs/macos.md), sem MDM: avisa quem está usando, fecha os programas com
// educação e, se algum continuar aberto (há algo por salvar), desiste do reinício em vez de perder o trabalho da pessoa.
//
// Quem segura a hora é o /sbin/shutdown do próprio macOS, que se desprende do agente: se o agente parar no meio, o reinício
// acontece do mesmo jeito, como no Linux e no Windows.
package macrestart

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/macsession"
	"github.com/tasantiago/patchd/internal/platform"
)

const (
	shutdownPath = "/sbin/shutdown"
	pkillPath    = "/usr/bin/pkill"
	fdesetupPath = "/usr/bin/fdesetup"

	// closeBefore: quanto antes da hora os programas são fechados.
	closeBefore = 90 * time.Second
	// lastCall: quanto antes da hora se decide: ainda há programa aberto, não reinicia.
	lastCall = 25 * time.Second
	poll     = 5 * time.Second
	// secondNotice: quanto antes da hora o aviso volta, se o primeiro foi há mais que o dobro disto.
	secondNotice = 5 * time.Minute
)

// Title: o título da janela do aviso.
const Title = "Reinício pedido pela equipe de TI"

// Restarter marca, acompanha e cancela o reinício. Os campos são injetáveis nos testes.
type Restarter struct {
	Mac macsession.Mac
	Run platform.Runner
	// Start roda o shutdown, que se desprende e fica esperando a hora.
	Start func(ctx context.Context, name string, args ...string) error
	// Tell mostra o recado na tela, sem esperar que o fechem.
	Tell func(ctx context.Context, title, text string) (string, error)
	Now  func() time.Time
	// Sleep espera d; falso se ctx acabou antes.
	Sleep func(ctx context.Context, d time.Duration) bool
	Log   func(msg string, args ...any)
	// Held: o agente desistiu do reinício; o servidor pode saber já.
	Held func()
	// Spawn acompanha o reinício em segundo plano. nil: uma goroutine; os testes acompanham na hora.
	Spawn func(f func())

	mu     sync.Mutex
	cancel context.CancelFunc
	held   string
}

// Sleep espera d, ou o fim de ctx.
func Sleep(ctx context.Context, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-t.C:
		return true
	}
}

// Schedule marca o reinício para daqui a delay. force: reinicia mesmo com algo por salvar, e mesmo que o Mac fique fora da
// rede até alguém digitar a senha.
func (r *Restarter) Schedule(ctx context.Context, jobID int64, delay time.Duration, force bool) error {
	people, err := r.Mac.Sessions(ctx)
	if err != nil {
		return fmt.Errorf("ver quem está usando o Mac: %w", err)
	}
	locked := r.fileVault(ctx)
	front := len(people) > 0 && people[0].Active
	if locked && !front && !force {
		return fmt.Errorf("%w: o FileVault está ligado e não há ninguém na frente deste Mac; depois de reiniciar, ele ficaria fora da rede até alguém digitar a senha na tela", jobs.ErrRefused)
	}
	minutes := int((delay + time.Minute - 1) / time.Minute)
	at := r.Now().Add(time.Duration(minutes) * time.Minute)
	if err := r.Start(ctx, shutdownPath, "-r", fmt.Sprintf("+%d", minutes), fmt.Sprintf("patchd (job %d): reinício pedido pela equipe de TI. Salve seu trabalho.", jobID)); err != nil {
		return err
	}
	// O acompanhamento dura mais que o ciclo que recebeu o job.
	fctx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
	}
	r.cancel, r.held = cancel, ""
	r.mu.Unlock()
	spawn := r.Spawn
	if spawn == nil {
		spawn = func(f func()) { go f() }
	}
	spawn(func() { r.follow(fctx, at, len(people) > 0, locked, force) })
	return nil
}

// fileVault: o disco pede a senha antes de o macOS subir. Sem saber, vale o cuidado: conta como ligado.
func (r *Restarter) fileVault(ctx context.Context) bool {
	out, err := r.Run.Run(ctx, fdesetupPath, "status")
	return err != nil || !strings.Contains(string(out), "FileVault is Off")
}

// notice: o recado, com a hora.
func notice(now, at time.Time, locked, force bool) string {
	left := int((at.Sub(now) + 30*time.Second) / time.Minute)
	when := fmt.Sprintf("às %s, em %d minutos", at.Local().Format("15:04"), left)
	if left <= 1 {
		when = "em 1 minuto"
	}
	text := "Este Mac vai reiniciar " + when + ", a pedido da equipe de TI.\n\nSalve o que estiver aberto. Um pouco antes, os programas fecham sozinhos"
	if force {
		text = "Este Mac vai reiniciar " + when + ", a pedido da equipe de TI.\n\nSalve agora o que estiver aberto: o que não for salvo se perde"
	} else {
		text += "; se algum pedir para salvar, responda na janela dele"
	}
	text += "."
	if locked {
		text += "\n\nDepois de reiniciar, digite a sua senha na tela para o Mac voltar a funcionar."
	}
	return text
}

func (r *Restarter) tell(ctx context.Context, text string) {
	if _, err := r.Tell(ctx, Title, text); err != nil {
		r.Log("reinício do Mac: o aviso não apareceu na tela", "error", err)
	}
}

// follow avisa, fecha os programas perto da hora e decide se o reinício segue.
func (r *Restarter) follow(ctx context.Context, at time.Time, people, locked, force bool) {
	if !people { // só a tela de entrada: ninguém a avisar, nada aberto
		return
	}
	r.tell(ctx, notice(r.Now(), at, locked, force))
	if left := at.Sub(r.Now()); left > 2*secondNotice {
		if !r.Sleep(ctx, left-secondNotice) {
			return
		}
		r.tell(ctx, notice(r.Now(), at, locked, force))
	}
	if force {
		return
	}
	if !r.Sleep(ctx, max(at.Sub(r.Now())-closeBefore, 0)) {
		return
	}
	open, err := r.closeAll(ctx, at)
	if ctx.Err() != nil || err == nil && len(open) == 0 {
		return // trocado por outro pedido, ou tudo fechado: o shutdown faz o resto
	}
	why := "o reinício foi cancelado: " + stayed(open) + ", e pode haver algo por salvar"
	if err != nil {
		why = "o reinício foi cancelado: não deu para conferir se há algo por salvar (" + err.Error() + ")"
	}
	if err := r.stop(ctx); err != nil {
		r.Log("reinício do Mac: não deu para cancelar", "error", err)
		return
	}
	r.mu.Lock()
	r.held = why
	r.mu.Unlock()
	r.Log("reinício do Mac cancelado", "motivo", why)
	r.tell(ctx, "O reinício deste Mac foi cancelado, porque "+stayed(open)+".\n\nSalve o que falta. Quando puder, reinicie pelo menu Apple › Reiniciar, ou avise a equipe de TI.")
	if r.Held != nil {
		r.Held()
	}
}

// stayed: "TextEdit continuou aberto", "TextEdit e Pages continuaram abertos".
func stayed(open []macsession.App) string {
	if len(open) > 1 {
		return macsession.Names(open) + " continuaram abertos"
	}
	return macsession.Names(open) + " continuou aberto"
}

// closeAll pede a todos os programas que fechem, em todas as sessões, e devolve os que continuam abertos.
func (r *Restarter) closeAll(ctx context.Context, at time.Time) ([]macsession.App, error) {
	people, err := r.Mac.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	for _, s := range people {
		if _, err := r.Mac.Quit(ctx, s); err != nil {
			return nil, err
		}
	}
	for {
		var open []macsession.App
		for _, s := range people {
			list, err := r.Mac.Apps(ctx, s)
			if err != nil {
				return nil, err
			}
			open = append(open, list...)
		}
		if len(open) == 0 || at.Sub(r.Now()) <= lastCall {
			return open, nil
		}
		if !r.Sleep(ctx, poll) {
			return open, ctx.Err()
		}
	}
}

// stop tira o shutdown que espera a hora. O pkill sai com 1 quando não há nenhum.
func (r *Restarter) stop(ctx context.Context) error {
	_, err := r.Run.Run(ctx, pkillPath, "-x", "shutdown")
	return err
}

// Abort cancela o reinício marcado.
func (r *Restarter) Abort(ctx context.Context) error {
	r.mu.Lock()
	if r.cancel != nil {
		r.cancel()
		r.cancel = nil
	}
	r.mu.Unlock()
	return r.stop(ctx)
}

// TakeHeld: por que o agente desistiu do reinício; "" se não desistiu. A resposta se lê uma vez.
func (r *Restarter) TakeHeld() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	why := r.held
	r.held = ""
	return why
}
