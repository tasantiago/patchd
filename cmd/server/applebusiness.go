package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/catalog/apple"
	"github.com/tasantiago/patchd/internal/config"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/safego"
	"github.com/tasantiago/patchd/internal/store"
)

func integrationKeygen(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("integration keygen", flag.ContinueOnError)
	fs.SetOutput(stderr)
	out := fs.String("out", "", "arquivo novo para a chave mestra das integrações")
	if err := fs.Parse(args); err != nil || *out == "" || fs.NArg() != 0 {
		return exitConfig
	}
	key, err := machinebox.Generate()
	if err != nil {
		return exitRuntime
	}
	f, err := os.OpenFile(*out, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		fmt.Fprintln(stderr, "não foi possível criar a chave; o arquivo não pode existir")
		return exitRuntime
	}
	_, writeErr := io.WriteString(f, machinebox.EncodePrivate(key))
	closeErr := f.Close()
	clear(key)
	if writeErr != nil || closeErr != nil {
		_ = os.Remove(*out)
		return exitRuntime
	}
	fmt.Fprintln(stdout, "Chave criada. Configure PATCHD_INTEGRATIONS_KEY_FILE e guarde uma cópia segura fora do banco.")
	return exitOK
}

func appleBusinessOptions(ctx context.Context, pg *store.Postgres, look config.Lookup, logger *slog.Logger) []api.Option {
	var master []byte
	secret, err := config.Secret(look, "PATCHD_INTEGRATIONS_KEY")
	if err != nil {
		logger.Warn("chave de integrações não pôde ser lida; Apple Business não autenticará")
	}
	if secret != "" {
		master, err = machinebox.ParsePrivate(secret)
		if err != nil {
			logger.Warn("chave de integrações inválida; Apple Business não autenticará")
		}
	}
	svc := ab.NewService(pg, master)
	safego.Loop(ctx, logger, "Apple Business", func(ctx context.Context) { svc.Run(ctx, logger) })
	safego.Loop(ctx, logger, "catálogo da Apple", func(ctx context.Context) { appleBusinessCatalogLoop(ctx, pg, logger) })
	return []api.Option{api.WithAppleBusiness(svc)}
}

// Reuses the existing pinned-TLS GDMF client and catalog tables. A disabled generic
// catalog scheduler does not prevent an enabled Apple integration from refreshing.
func appleBusinessCatalogLoop(ctx context.Context, pg *store.Postgres, logger *slog.Logger) {
	ticker := time.NewTicker(30 * time.Minute)
	defer ticker.Stop()
	for {
		c, err := pg.Integration(ctx)
		if err == nil && c.Enabled {
			_, at, e := pg.AppleCatalog(ctx)
			if e == nil && (at == nil || time.Since(*at) >= 6*time.Hour) {
				work, cancel := context.WithTimeout(ctx, 2*time.Minute)
				client, fetchErr := apple.NewClient("patchd/apple-business")
				var versions []apple.GDMFVersion
				var hash string
				if fetchErr == nil {
					lockErr := withCatalogLock(work, pg, func() {
						versions, hash, fetchErr = client.FetchGDMF(work)
						if fetchErr == nil && len(versions) > 0 {
							fetchErr = pg.SaveAppleVersions(work, versions, hash)
						}
					})
					if lockErr != nil {
						fetchErr = lockErr
					}
				}
				cancel()
				if fetchErr != nil && ctx.Err() == nil {
					logger.Warn("catálogo Apple Business não atualizado; cache anterior preservado")
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
