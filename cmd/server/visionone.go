package main

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/store"
)

// visionOneOptions liga a integração com o Trend Vision One (docs/visionone.md): o token fica
// selado com a chave mestra das integrações (a mesma do Apple Business); sem ela, o painel
// avisa e nada sincroniza. O laço confere a cada minuto se é hora (pedida ou vencida), com a
// trava: um servidor por vez.
func visionOneOptions(ctx context.Context, pg *store.Postgres, look config.Lookup, logger *slog.Logger) []api.Option {
	var master []byte
	if secret, err := config.Secret(look, "PATCHD_INTEGRATIONS_KEY"); err == nil && secret != "" {
		if master, err = machinebox.ParsePrivate(secret); err != nil {
			master = nil
		}
	}
	svc := &visionone.Service{Store: pg, Master: master, HTTP: &http.Client{Timeout: 2 * time.Minute},
		Machines: func(ctx context.Context) ([]visionone.Machine, error) { return api.FleetMachines(ctx, pg) }}
	go svc.Run(ctx, logger)
	return []api.Option{api.WithVisionOne(svc)}
}
