package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/tasantiago/patchd/internal/bait"
	"github.com/tasantiago/patchd/internal/buildinfo"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/localadmin"
	"github.com/tasantiago/patchd/internal/logging"
	"github.com/tasantiago/patchd/internal/platform"
)

// Nome do serviço e limites do log em arquivo.
const (
	serviceName    = "patchd-agent"
	logFileMaxSize = 10 << 20 // 10 MB por arquivo
	logFileKeep    = 3        // agent.log, .1, .2, .3: até 40 MB de histórico
)

const serviceUsage = `uso: patchd-agent service <comando> [opções do agente]

comandos:
  install     instala e inicia o serviço (exige administrador/root; a máquina já registrada)
  uninstall   para e remove o serviço (a pasta de dados e a credencial ficam)
  pause       o agente que for parado fica parado: 2h, ou o tempo dado (30m, 8h, 3d)
  resume      encerra a pausa
  run         o que o gerenciador de serviços executa; no terminal, roda em primeiro plano
`

// runService despacha "patchd-agent service ...".
func runService(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, serviceUsage)
		return exitConfig
	}
	switch args[0] {
	case "install":
		return serviceInstall(args[1:], look, stdout, stderr)
	case "pause", "resume": // docs/recuperacao.md
		return runPause(args, look, stdout, stderr)
	case "recovery": // só o serviço de recuperação o chama
		return runRecovery(args[1:], look, stderr)
	case "recovery-on", "recovery-off": // o agente do Linux, por fora das proteções do serviço dele
		do := removeRecoveryHere
		if args[0] == "recovery-on" {
			do = func() error { return installRecoveryHere(args[1:]) }
		}
		if err := do(); err != nil {
			fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
			return exitRuntime
		}
		return exitOK
	case "uninstall":
		if !requireAdmin(stderr) {
			return exitRuntime
		}
		if err := removeRecovery(); err != nil { // primeiro: senão ela poria o agente de volta
			fmt.Fprintf(stderr, "patchd-agent: aviso: tirar a recuperação do agente: %v\n", err)
		}
		code := serviceUninstall(stdout, stderr)
		if err := removeRecovery(); err != nil { // de novo: o agente, até parar, podia estar justamente a pô-la
			fmt.Fprintf(stderr, "patchd-agent: aviso: tirar a recuperação do agente: %v\n", err)
		}
		_ = os.Remove(filepath.Join(config.String(look, "PATCHD_DATA_DIR", platform.DataDir()), recoveryMark))
		undoIsolationOnRemoval(look, stdout, stderr) // sem o agente, ninguém soltaria a máquina
		if s := localadmin.NewSwitch(config.String(look, "PATCHD_DATA_DIR", platform.DataDir()), func(string, ...any) {}); s != nil {
			if err := s.Off(); err != nil { // nem desligaria a conta ligada para um atendimento
				fmt.Fprintf(stderr, "patchd-agent: aviso: a conta de administrador local ligada para um atendimento não foi desligada: %v\n", err)
			}
		}
		bait.RemoveAll(config.String(look, "PATCHD_DATA_DIR", platform.DataDir()), baitHomes)
		if err := removeCentralLink(); err != nil { // a reinstalação (install) não tira o atalho
			fmt.Fprintf(stderr, "patchd-agent: aviso: atalho da Central: %v\n", err)
		}
		return code
	case "run":
		return serviceRun(args[1:], look, stderr)
	default:
		fmt.Fprintf(stderr, "patchd-agent: comando de serviço desconhecido %q\n\n%s", args[0], serviceUsage)
		return exitConfig
	}
}

// serviceRun roda o laço. Sob o gerenciador de serviços, protege a pasta de dados e usa o
// log do sistema escolhido para ele (serviceLog); no terminal, usa o stderr.
func serviceRun(args []string, look config.Lookup, stderr io.Writer) int {
	cfg, err := loadAgentConfig(args, look, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var usageErr *config.UsageError
	if errors.As(err, &usageErr) {
		return exitConfig
	}
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: configuração inválida:\n%v\n", err)
		return exitConfig
	}

	asService := isServiceProcess()
	var dirNotes []string // Aula 20.6: o que a proteção da pasta corrigiu, para o log
	if asService {
		if err := protectDataDir(cfg.DataDir, func(n string) { dirNotes = append(dirNotes, n) }); err != nil {
			// Ainda não há log próprio: vai para o stderr que o gerenciador guardar (se guardar).
			fmt.Fprintf(stderr, "patchd-agent: proteger %s: %v\n", cfg.DataDir, err)
			return exitRuntime
		}
	}
	out, closeLog, err := serviceLog(cfg.DataDir, asService, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: abrir o log: %v\n", err)
		return exitRuntime
	}
	defer closeLog()

	logger, err := logging.New(out, cfg.LogLevel, cfg.LogFormat)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitConfig
	}
	logger = logger.With("app", "patchd-agent", "version", buildinfo.Get().Version)
	for _, n := range dirNotes {
		logger.Warn("pasta de dados corrigida na partida", "detalhe", n)
	}

	loop := func(ctx context.Context, started []string) int {
		var firstTry func(error)
		if asService {
			firstTry = fromInstaller(logger, &cfg, &args, started)
		}
		var beat *heartbeat
		if asService {
			beat = newHeartbeat(ctx, cfg.DataDir, logger)
		}
		if beat != nil {
			defer beat.Leaving(ctx)
		}
		return runLoop(ctx, logger, loopOptions{
			Beat:           beat,
			DataDir:        cfg.DataDir,
			ServerURL:      cfg.ServerURL,
			OfflineCatalog: cfg.OfflineCatalog,
			CAFile:         cfg.CAFile,
			Interval:       cfg.CheckinInterval,
			AllowContainer: allowContainer(look),
			AutoUpdate:     asService,
			ServiceArgs:    args,
			UserApp:        cfg.UserApp,
			AllowedSigners: cfg.AllowedSigners,
			NoTerminal:     cfg.NoTerminal,
			NoScreen:       cfg.NoScreen,
			FirstTry:       firstTry,
		})
	}
	if asService {
		return runAsService(logger, loop)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return loop(ctx, nil)
}
