package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/tasantiago/patchd/internal/remoteaccess"
)

// closeRustDeskLeftover fecha a janela da senha temporária do RustDesk que um agente anterior
// tenha deixado aberta (o patchd não configura mais o RustDesk; quem fechava a janela no prazo
// era o agente anterior). Tenta ao subir e, se o RustDesk recusar, de 5 em 5 minutos, até
// fechar ou o agente parar. Sem janela registrada (o normal), não faz nada.
func closeRustDeskLeftover(ctx context.Context, l *remoteaccess.Leftover, logger *slog.Logger) {
	if !l.Pending() {
		return
	}
	for {
		closed, err := l.Close(ctx)
		switch {
		case err == nil && closed:
			logger.Warn("RustDesk: a senha temporária deixada aberta pelo agente anterior foi fechada (senha trocada, só o aceite na tela vale)")
			return
		case err == nil:
			return // o RustDesk foi desinstalado: só o registro saiu
		}
		logger.Error("RustDesk: a senha temporária deixada aberta pelo agente anterior não fechou; tento de novo em 5 minutos", "error", err)
		t := time.NewTimer(5 * time.Minute)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}
