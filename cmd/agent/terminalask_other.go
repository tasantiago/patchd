//go:build !windows

package main

import (
	"context"
	"fmt"

	"github.com/tasantiago/patchd/internal/askscreen"
	"github.com/tasantiago/patchd/internal/jobs"
)

// newTerminalAsk: o pedido do suporte para rodar comandos (docs/terminal.md, "Pelo Telegram,
// com a permissão do usuário"), no Linux (zenity na sessão gráfica) e no macOS (osascript na
// sessão do console): "Não" como padrão, 1 minuto para responder. can: a máquina tem como perguntar
// agora; o Linux sem o zenity não tem, e o agente não anuncia.
func newTerminalAsk() (ask func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error), can func() bool) {
	a := askscreen.New()
	return func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error) {
		text := fmt.Sprintf("%s, do suporte, pede para rodar comandos neste computador, como administrador (root), até as %s.\n\n"+
			"Motivo: %s\n\nCada comando fica registrado.\n\n"+
			"Permitir? (sem resposta em 1 minuto, o pedido é recusado)", p.By, p.Until.Local().Format("15:04"), p.Reason)
		ok, who, err := a.Ask(ctx, "patchd: pedido do suporte para rodar comandos", text)
		return who, ok, err
	}, a.Available
}
