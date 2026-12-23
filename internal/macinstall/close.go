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

// Closer fecha o programa aberto na campanha que pede isso, com aviso (docs/macos.md). Nada fecha à força: quem tem algo por salvar
// continua aberto, e o pedido é adiado.
type Closer struct {
	Mac macsession.Mac
	// Tell mostra o recado na tela, sem esperar que o fechem.
	Tell func(ctx context.Context, title, text string) (string, error)
	// Sleep espera d; falso se ctx acabou antes.
	Sleep func(ctx context.Context, d time.Duration) bool
}

// CloseTitle: o título da janela do aviso.
const CloseTitle = "A equipe de TI vai atualizar um programa"

// De quanto em quanto se olha se a pessoa já fechou, e se tudo do programa já saiu.
const (
	watch  = 15 * time.Second
	leave  = 2 * time.Second
	leaves = 5
)

// close avisa, espera o prazo e pede que o programa do executável exe feche. note: o que aconteceu, para o detalhe do job. O erro é o
// motivo de ele continuar aberto.
func (e *Executor) close(ctx context.Context, exe string, minutes int, run runner) (note string, err error) {
	c := e.Closer
	people, err := c.Mac.Sessions(ctx)
	if err != nil {
		return "", fmt.Errorf("ver quem está usando o Mac: %w", err)
	}
	app, _, _ := strings.Cut(exe, "/Contents/MacOS/")
	name, notice, now := strings.TrimSuffix(path.Base(app), ".app"), time.Duration(minutes)*time.Minute, time.Now()
	if e.now != nil {
		now = e.now()
	}
	// Sem ninguém na tela, não há a quem avisar; esperar e fechar com educação continuam valendo.
	_, _ = c.Tell(ctx, CloseTitle, fmt.Sprintf("O programa %s fecha sozinho às %s, em %d minutos, para ser atualizado.\n\nSalve agora o que estiver aberto nele. Depois da atualização, é só abrir de novo.",
		name, now.Add(notice).Format("15:04"), minutes))
	open := func() bool { p, err := running(ctx, exe, run); return p != "" || err != nil } // sem saber, conta como aberto
	for waited := time.Duration(0); waited < notice && open(); waited += watch {
		if !c.Sleep(ctx, watch) {
			return "", ctx.Err()
		}
	}
	still, err := c.Mac.CloseInside(ctx, people, app, c.Sleep)
	if err != nil {
		return "", err
	}
	if len(still) > 0 {
		return "", fmt.Errorf("continuou aberto depois do aviso de %d min, e pode haver algo por salvar", minutes)
	}
	// O processo e os ajudantes dele levam um instante para sair. O ajudante que fica não segura: quem decide é o Installomator.
	inside := func(p string) bool { return strings.HasPrefix(p, app+"/") }
	for range leaves {
		if list, err := processes(ctx, run); err == nil && !slices.ContainsFunc(list, inside) {
			break
		}
		if !c.Sleep(ctx, leave) {
			return "", ctx.Err()
		}
	}
	if open() { // o que não é da sessão de ninguém não recebeu o pedido
		return "", fmt.Errorf("continuou aberto depois do aviso de %d min", minutes)
	}
	return fmt.Sprintf("%s estava aberto e fechou, com aviso de %d min; ", name, minutes), nil
}
