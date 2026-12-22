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
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/store"
)

// visionOneOptions liga a integração com o Trend Vision One (docs/visionone.md): o token fica
// selado com a chave mestra das integrações (a mesma do Apple Business); sem ela, o painel
// avisa e nada sincroniza. O laço confere a cada minuto se é hora (pedida ou vencida), com a
// trava: um servidor por vez.
func visionOneOptions(ctx context.Context, pg *store.Postgres, look config.Lookup, logger *slog.Logger) []api.Option {
	master, problem := integrationsMaster(look)
	if problem != "" {
		logger.Warn("chave mestra das integrações indisponível; Vision One não guarda nem usa o token", "motivo", problem)
	}
	svc := &visionone.Service{Store: pg, Master: master, MasterProblem: problem, HTTP: &http.Client{Timeout: 2 * time.Minute},
		Machines: func(ctx context.Context) ([]visionone.Machine, error) { return api.FleetMachines(ctx, pg) }}
	safego.Loop(ctx, logger, "Vision One", func(ctx context.Context) { svc.Run(ctx, logger) })
	return []api.Option{api.WithVisionOne(svc)}
}

// integrationsMaster lê a chave mestra das integrações e, sem ela, diz por quê (nunca com o
// conteúdo do arquivo): a variável ausente, o arquivo que o processo não lê (caminho, montagem
// ou permissão) ou o conteúdo fora do formato.
func integrationsMaster(look config.Lookup) ([]byte, string) {
	secret, err := config.Secret(look, "PATCHD_INTEGRATIONS_KEY")
	switch {
	case err != nil:
		return nil, err.Error() + " (confira a montagem do arquivo no contêiner e a leitura para o usuário 65532)"
	case secret == "":
		return nil, "PATCHD_INTEGRATIONS_KEY_FILE não está definida no ambiente do servidor (o contêiner foi recriado depois de mudar o .env?)"
	}
	master, err := machinebox.ParsePrivate(secret)
	if err != nil {
		return nil, "o arquivo da chave está fora do formato: uma linha patchd_mbox_ seguida de 43 caracteres (base64url de 32 bytes)"
	}
	return master, ""
}
