package macinstall

import (
	"context"
	"fmt"
	"path"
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
	if !c.Sleep(ctx, notice) {
		return "", ctx.Err()
	}
	still, err := c.Mac.CloseInside(ctx, people, app, c.Sleep)
	if err != nil {
		return "", err
	}
	if len(still) > 0 {
		return "", fmt.Errorf("continuou aberto depois do aviso de %d min, e pode haver algo por salvar", minutes)
	}
	// O processo leva um instante para sair; e o que não é da sessão de ninguém não recebeu o pedido.
	for range 5 {
		if open, err := running(ctx, exe, run); err == nil && !open {
			return fmt.Sprintf("%s estava aberto e fechou, com aviso de %d min; ", name, minutes), nil
		}
		if !c.Sleep(ctx, 2*time.Second) {
			return "", ctx.Err()
		}
	}
	return "", fmt.Errorf("continuou aberto depois do aviso de %d min", minutes)
}
