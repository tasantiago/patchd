package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/remoteaccess"
)

// remoteAccessJob: o executor do job acesso_remoto (docs/acesso-remoto.md, seção 6). Abre a
// senha com a caixa desta máquina e a entrega direto ao RustDesk; ela não vai para log, estado
// nem resultado. nil sem o RustDesk (fora do Windows) ou sem a caixa.
func remoteAccessJob(rd *remoteaccess.RustDesk, boxPriv []byte) func(context.Context, jobs.RemoteAccessParams) (string, error) {
	if rd == nil || boxPriv == nil {
		return nil
	}
	pub, err := machinebox.Public(boxPriv)
	if err != nil {
		return nil
	}
	keyID := machinebox.KeyID(pub)
	return func(ctx context.Context, p jobs.RemoteAccessParams) (string, error) {
		switch p.Action {
		case jobs.RemoteAccessEnd:
			return rd.End(ctx)
		case jobs.RemoteAccessGrant:
		default:
			return "", fmt.Errorf("%w: ação %q", jobs.ErrRefused, p.Action)
		}
		if err := p.CheckWindow(time.Now()); err != nil {
			return "", fmt.Errorf("%w: %v", jobs.ErrRefused, err)
		}
		if p.BoxKey != keyID {
			return "", fmt.Errorf("%w: a senha foi fechada para outra chave da caixa (%s; esta máquina tem %s)", jobs.ErrRefused, p.BoxKey, keyID)
		}
		sealed, err := base64.StdEncoding.DecodeString(p.Sealed)
		if err != nil {
			return "", fmt.Errorf("%w: senha fechada ilegível", jobs.ErrRefused)
		}
		pw, err := machinebox.Open(boxPriv, machinebox.PurposeRemoteAccess, sealed)
		if err != nil {
			return "", fmt.Errorf("%w: %v", jobs.ErrRefused, err)
		}
		defer clear(pw)
		return rd.Unattended(ctx, string(pw), p.Until)
	}
}

// remoteAccessTicker fecha a janela da senha temporária na hora certa, fora do check-in (que
// pode demorar uma hora): confere a cada minuto, até o agente parar.
func remoteAccessTicker(ctx context.Context, rd *remoteaccess.RustDesk, logger *slog.Logger) {
	if rd == nil {
		return
	}
	t := time.NewTicker(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if rd.Tick(ctx) {
				logger.Warn("acesso remoto sem aprovação encerrado: o prazo acabou; a senha foi trocada e só o aceite na tela vale")
			}
		}
	}
}
