package userapp

import (
	"context"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
)

// WatchPresenting conta ao agente, a cada every, enquanto há uma apresentação em tela cheia nesta
// sessão (docs/nao-atrapalhar.md): o agente roda como serviço e não vê a tela. Só o "sim" vai, e só
// até o agente; sem apresentação, nada é dito.
func (a *App) WatchPresenting(ctx context.Context, every time.Duration, presenting func() bool) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		if !presenting() {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		_, _ = a.Call(cctx, localapi.Request{Op: localapi.OpPresenting}) // agente anterior: recusa, e tudo bem
		cancel()
	}
}
