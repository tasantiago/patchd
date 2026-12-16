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
// sessão do console): "Não" como padrão, 1 minuto para responder. nil: a máquina não tem
// como perguntar (Linux sem zenity); o agente não anuncia e recusa.
func newTerminalAsk() func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error) {
	a := askscreen.New()
	if !a.Available() {
		return nil
	}
	return func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error) {
		text := fmt.Sprintf("%s, do suporte, pede para rodar comandos neste computador, como administrador (root), até as %s.\n\n"+
			"Motivo: %s\n\nCada comando fica registrado.\n\n"+
			"Permitir? (sem resposta em 1 minuto, o pedido é recusado)", p.By, p.Until.Local().Format("15:04"), p.Reason)
		ok, who, err := a.Ask(ctx, "patchd: pedido do suporte para rodar comandos", text)
		return who, ok, err
	}
}
