package main

import (
	"context"
	"fmt"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/telaremota"
)

// newTerminalAsk: o pedido do suporte para rodar comandos (docs/terminal.md, "Pelo Telegram,
// com a permissão do usuário"). A pergunta é a mesma caixa da Tela remota: na tela de quem
// está logado, por cima de tudo, "Não" como padrão, 1 minuto para responder.
func newTerminalAsk() (ask func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error), can func() bool) {
	return func(ctx context.Context, p jobs.TerminalAskParams) (string, bool, error) {
		text := fmt.Sprintf("%s, do suporte, pede para rodar comandos neste computador, como administrador, até as %s.\n\n"+
			"Motivo: %s\n\nCada comando fica registrado.\n\n"+
			"Permitir? (sem resposta em 1 minuto, o pedido é recusado)", p.By, p.Until.Local().Format("15:04"), p.Reason)
		ok, who, err := telaremota.AskText(ctx, "patchd: pedido do suporte para rodar comandos", text)
		return who, ok, err
	}, always
}

// always: o Windows tem a janela dele.
func always() bool { return true }
