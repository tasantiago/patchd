package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/diag"
	"github.com/tasantiago/patchd/internal/isolate"
	"github.com/tasantiago/patchd/internal/platform"
)

// newIsolator monta o isolamento da rede (docs/isolar.md). nil: este sistema não isola.
func newIsolator(dir string, client *agent.Client, route *agent.Route, logger *slog.Logger) *isolate.Isolator {
	iso := isolate.New(dir, logger.Warn)
	if iso == nil || !iso.Able() {
		return nil
	}
	iso.DNS = diag.DNSServers
	iso.Addrs = func() []string {
		out := []string{isolate.ServerAddr(client.BaseURL)}
		if r := route.Relay(); r != "" {
			out = append(out, r)
		}
		return out
	}
	iso.Reach = func(ctx context.Context) error {
		// O nome primeiro: sem o DNS, o agente se perde na próxima troca de endereço.
		if u, err := url.Parse(client.BaseURL); err == nil && net.ParseIP(u.Hostname()) == nil && !route.ViaRelay() {
			if _, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname()); err != nil {
				return err
			}
		}
		client.HTTP.CloseIdleConnections()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(client.BaseURL, "/")+"/healthz", nil)
		if err != nil {
			return err
		}
		req.Close = true // uma conexão nova: é ela que as regras precisam deixar passar
		resp, err := client.HTTP.Do(req)
		if err != nil {
			return err
		}
		_ = resp.Body.Close()
		return nil // qualquer resposta serve: o servidor está ao alcance
	}
	return iso
}

const isolationUsage = `uso: patchd-agent isolamento [-desfazer] [-data-dir PASTA]

Sem opção, diz se este computador está isolado da rede. Com -desfazer (como administrador), volta à
rede agora: para quando o servidor não consegue mais soltá-lo. O servidor fica sabendo.
`

// runIsolation: patchd-agent isolamento.
func runIsolation(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("isolamento", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { fmt.Fprint(stderr, isolationUsage) }
	undo := fs.Bool("desfazer", false, "volta à rede agora")
	dir := fs.String("data-dir", config.String(look, "PATCHD_DATA_DIR", platform.DataDir()), "pasta de dados do agente")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return exitOK
		}
		return exitConfig
	}
	if !requireAdmin(stderr) {
		return exitRuntime
	}
	warn := func(msg string, args ...any) { fmt.Fprintln(stderr, append([]any{"patchd-agent:", msg}, args...)...) }
	if !*undo {
		iso := isolate.New(*dir, warn)
		if r := iso.Report(); r != nil {
			fmt.Fprintf(stdout, "isolado da rede desde %s, até %s (job %d)\n", r.Since.Local().Format("02/01 15:04"), r.Until.Local().Format("02/01 15:04"), r.JobID)
		} else {
			fmt.Fprintln(stdout, "este computador não está isolado")
		}
		return exitOK
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	found, err := isolate.Undo(ctx, *dir, warn)
	switch {
	case err != nil:
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitRuntime
	case !found:
		fmt.Fprintln(stdout, "este computador não está isolado")
	default:
		fmt.Fprintln(stdout, "isolamento desfeito: de volta à rede")
	}
	return exitOK
}

// undoIsolationOnRemoval: o agente está saindo da máquina; isolada, ela ficaria presa.
func undoIsolationOnRemoval(look config.Lookup, stdout, stderr io.Writer) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	found, err := isolate.Undo(ctx, config.String(look, "PATCHD_DATA_DIR", platform.DataDir()), func(string, ...any) {})
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: aviso: o isolamento da rede não foi desfeito: %v\n", err)
	} else if found {
		fmt.Fprintln(stdout, "o computador estava isolado da rede pelo patchd: isolamento desfeito")
	}
}
