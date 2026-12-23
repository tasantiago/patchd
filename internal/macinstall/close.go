package macinstall

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/macsession"
)

// Closer fecha o programa aberto na campanha que pede isso, com aviso (docs/macos.md). Nada fecha à força: quem tem algo por salvar, ou
// uma pergunta na tela, continua aberto, e o pedido é adiado. O que o agente fechou abre de novo depois: o OneDrive fechado de madrugada
// não sincronizaria mais nada até alguém notar.
type Closer struct {
	Mac macsession.Mac
	// Tell mostra o recado na tela, sem esperar que o fechem.
	Tell func(ctx context.Context, title, text string) (string, error)
	// Sleep espera d; falso se ctx acabou antes.
	Sleep func(ctx context.Context, d time.Duration) bool
}

// CloseTitle: o título da janela do aviso.
const CloseTitle = "A equipe de TI vai atualizar um programa"

const (
	watch = 15 * time.Second // de quanto em quanto se olha se a pessoa já fechou
	// again: quanto antes da hora o aviso volta, se o primeiro foi há mais que o dobro disto. A janela some sozinha em 10 minutos.
	again  = 5 * time.Minute
	leave  = 2 * time.Second // e se tudo do programa já saiu
	leaves = 5
)

// close avisa, espera o prazo e pede que o programa do executável exe feche. note: o que aconteceu, para o detalhe do job. O erro é o
// motivo de ele continuar aberto. reopen, para o fim, com erro ou sem, abre de novo o programa nas sessões em que o agente o fechou.
func (e *Executor) close(ctx context.Context, exe string, minutes int, run runner) (note string, reopen func(), err error) {
	c := e.Closer
	app, _, _ := strings.Cut(exe, "/Contents/MacOS/")
	var closed []macsession.Session
	reopen = func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), askLimit) // também quando o agente está parando
		defer cancel()
		for _, s := range closed {
			_ = c.Mac.Open(ctx, s, app)
		}
	}
	people, err := c.Mac.Sessions(ctx)
	if err != nil {
		return "", reopen, fmt.Errorf("ver quem está usando o Mac: %w", err)
	}
	name, notice, now := strings.TrimSuffix(path.Base(app), ".app"), time.Duration(minutes)*time.Minute, time.Now()
	if e.now != nil {
		now = e.now()
	}
	at := now.Add(notice).Format("15:04")
	tell := func(left time.Duration) error {
		_, err := c.Tell(ctx, CloseTitle, fmt.Sprintf("O programa %s fecha sozinho às %s, em %d minutos, para ser atualizado.\n\nSalve agora o que estiver aberto nele. Se ele fechar sozinho, abre de novo depois da atualização.",
			name, at, left/time.Minute))
		return err
	}
	// Sem ninguém na tela, não há a quem avisar; esperar e fechar com educação continuam valendo.
	told := tell(notice)
	open := func() bool { p, err := running(ctx, exe, run); return p != "" || err != nil } // sem saber, conta como aberto
	for left := notice; left > 0 && open(); left -= watch {
		if left == again && notice > 2*again {
			told = tell(left)
		}
		if !c.Sleep(ctx, watch) {
			return "", reopen, ctx.Err()
		}
	}
	var still []macsession.App
	if closed, still, err = c.Mac.CloseInside(ctx, people, app, c.Sleep); err != nil {
		return "", reopen, err
	}
	if len(still) > 0 {
		return "", reopen, fmt.Errorf("continuou aberto depois do aviso de %d min: há algo por salvar, ou uma pergunta dele na tela", minutes)
	}
	// O processo e os ajudantes dele levam um instante para sair. O ajudante que fica não segura: quem decide é o Installomator.
	inside := func(p string) bool { return strings.HasPrefix(p, app+"/") }
	for range leaves {
		if list, err := processes(ctx, run); err == nil && !slices.ContainsFunc(list, inside) {
			break
		}
		if !c.Sleep(ctx, leave) {
			return "", reopen, ctx.Err()
		}
	}
	if open() { // o que não é da sessão de ninguém não recebeu o pedido
		return "", reopen, fmt.Errorf("continuou aberto depois do aviso de %d min", minutes)
	}
	note = fmt.Sprintf("%s estava aberto e fechou, com aviso de %d min; ", name, minutes)
	if told != nil {
		note = fmt.Sprintf("%s estava aberto e fechou; o aviso não apareceu na tela (%v); ", name, told)
	}
	return note, reopen, nil
}
