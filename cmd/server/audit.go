package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/store"
)

// "patchd-server audit" (Aula 15.13): a trilha de auditoria no terminal, do mais novo para o
// mais antigo. Sem o IP de origem nem o request_id: a saída costuma ir para um chamado; os
// dois ficam no banco e no painel (Aula 15.14).

const auditUsage = `uso: patchd-server audit [-n 50] [-user NOME] [-action AÇÃO|PREFIXO.] [-since 24h]
       patchd-server audit -verify

Mostra a trilha de auditoria: logins, ações pelo painel e exportações.
  -action patch.aprovar   uma ação
  -action patch.          todas as que começam com "patch."
  -since 168h             só os últimos 7 dias
  -verify                 confere a corrente da trilha (cada evento leva o hash do anterior):
                          sai com 0 se íntegra, 1 se quebrada; mostra o último id e hash
                          para comparar com a âncora do log ("auditoria: âncora")
`

type auditReader interface {
	AuditEvents(ctx context.Context, f store.AuditFilter) ([]store.AuditEvent, error)
	VerifyAuditChain(ctx context.Context) (store.AuditChain, error)
}

func runAudit(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	cfg, err := loadServerConfig(nil, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.DatabaseURL == "" {
		fmt.Fprintln(stderr, "patchd-server: a trilha de auditoria exige o PostgreSQL (PATCHD_DATABASE_URL ou PATCHD_DATABASE_URL_FILE)")
		return exitConfig
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	pool, err := store.Connect(ctx, cfg.DatabaseURL, 10*time.Second)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	defer pool.Close()
	if err := store.Migrate(ctx, pool, slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))); err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	return auditCommand(ctx, store.NewPostgres(pool), args, time.Now(), stdout, stderr)
}

func auditCommand(ctx context.Context, st auditReader, args []string, now time.Time, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("audit", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { _, _ = io.WriteString(stderr, auditUsage) }
	n := fs.Int("n", 50, "quantos eventos")
	user := fs.String("user", "", "só deste usuário")
	action := fs.String("action", "", "só desta ação (ou prefixo terminado em ponto)")
	since := fs.Duration("since", 0, "só dos últimos (ex.: 24h)")
	verify := fs.Bool("verify", false, "conferir a corrente da trilha")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		_, _ = io.WriteString(stderr, auditUsage)
		return exitConfig
	}
	if *verify {
		c, err := st.VerifyAuditChain(ctx)
		if err != nil {
			fmt.Fprintf(stderr, "patchd-server: %v\n", err)
			return exitRuntime
		}
		if !c.OK() {
			fmt.Fprintf(stdout, "trilha QUEBRADA no evento %d: %s (%d eventos conferidos)\n", c.BrokenID, c.Problem, c.Chained)
			return exitRuntime
		}
		fmt.Fprintf(stdout, "trilha íntegra: %d eventos encadeados (do %d ao %d), %d anteriores ao encadeamento\núltimo: id %d, hash %s\n",
			c.Chained, c.FirstID, c.LastID, c.Legacy, c.LastID, c.LastHash)
		return exitOK
	}
	if *n < 1 || *n > store.MaxAuditPage || *since < 0 {
		fmt.Fprintf(stderr, "patchd-server: -n de 1 a %d; -since positivo\n", store.MaxAuditPage)
		return exitConfig
	}
	f := store.AuditFilter{Username: strings.TrimSpace(*user), Action: strings.TrimSpace(*action), Limit: *n}
	if *since > 0 {
		f.Since = now.Add(-*since)
	}
	list, err := st.AuditEvents(ctx, f)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-server: %v\n", err)
		return exitRuntime
	}
	if len(list) == 0 {
		fmt.Fprintln(stdout, "nenhum evento com esse filtro")
		return exitOK
	}
	w := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "QUANDO (UTC)\tUSUÁRIO\tORIGEM\tAÇÃO\tALVO\tDETALHE")
	for _, e := range list {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", e.At.UTC().Format("2006-01-02 15:04:05"), e.Username, dashIf(e.Source),
			api.AuditLabel(e.Action), dashIf(e.Target), dashIf(e.Detail))
	}
	_ = w.Flush()
	return exitOK
}

func dashIf(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// auditAnchorStore: o último evento encadeado da trilha.
type auditAnchorStore interface {
	AuditAnchor(ctx context.Context) (int64, string, error)
}

// auditAnchorEvery: a âncora vai para o log uma vez por dia (e logo depois de subir).
const auditAnchorEvery = 24 * time.Hour

// auditAnchorLoop escreve no log do servidor o último id e hash da trilha (migração 0097). O
// log fica fora do banco (journald, ou o coletor de logs): quem apagar os eventos mais novos
// do banco não apaga a âncora, e a conferência (patchd-server audit -verify, ou o painel)
// mostra um último id menor que o da âncora.
func auditAnchorLoop(ctx context.Context, logger *slog.Logger, st auditAnchorStore) {
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			logAuditAnchor(ctx, logger, st)
			t.Reset(auditAnchorEvery)
		}
	}
}

func logAuditAnchor(ctx context.Context, logger *slog.Logger, st auditAnchorStore) {
	id, hash, err := st.AuditAnchor(ctx)
	switch {
	case err != nil && ctx.Err() == nil:
		logger.Warn("auditoria: âncora não lida", "error", err)
	case err == nil && id > 0:
		logger.Info("auditoria: âncora", "ultimo_id", id, "hash", hash)
	}
}
