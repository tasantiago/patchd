//go:build !windows

package userapp

import (
	"context"
	"errors"
)

// ErrNoTray: não há onde pôr o ícone (no Linux sem área de notificação; nos outros sistemas,
// ainda não há ícone). A Central segue sem ele (RunHeadless).
var ErrNoTray = errors.New("sem área de notificação para o ícone")

// TrayOptions é o que o ícone precisa.
type TrayOptions struct {
	Tooltip string
	Open    func(tab string)
	Notices <-chan Notice
}

// RunHeadless: a Central sem ícone. Os avisos vão para as notificações do sistema (notify-send
// no Linux, a Central de Notificações no Mac); a página abre pelo item do menu de aplicativos
// ou pelo "-abrir".
func RunHeadless(ctx context.Context, opts TrayOptions) error {
	for {
		select {
		case <-ctx.Done():
			return nil
		case n, ok := <-opts.Notices:
			if !ok {
				<-ctx.Done()
				return nil
			}
			if title, text := noticeText(n); text != "" {
				desktopNotify(ctx, title, text)
			}
		}
	}
}
