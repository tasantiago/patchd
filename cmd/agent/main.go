// Comando patchd-agent: agente que coleta inventário, escaneia patches e executa jobs.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/tasantiago/patchd/internal/buildinfo"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/inventory"
	"github.com/tasantiago/patchd/internal/logging"
	"github.com/tasantiago/patchd/internal/patch"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/tempadmin"
)

// Códigos de saída do agente.
const (
	exitOK      = 0
	exitRuntime = 1 // falha durante a execução (coleta, rede etc.)
	exitConfig  = 2 // mesma convenção do pacote flag para erro de uso
)

const (
	// scanCommandTimeout é o prazo de cada comando de busca (o dnf pode baixar metadados).
	scanCommandTimeout = 15 * time.Minute
	// installTimeout: prazo de cada comando do job update (Aula 8.4), download incluído.
	installTimeout = 30 * time.Minute
	// scanEvery é o período da busca de atualizações (RNF-03: uma vez por dia).
	scanEvery = 24 * time.Hour
)

func main() {
	os.Exit(run(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}

// run concentra a lógica do agente. Argumentos, ambiente e saídas chegam como
// parâmetros para que a função possa ser testada sem criar um processo.
func run(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	info := buildinfo.Get()

	// Subcomandos: "identity", "enroll [opções]", "install [opções]",
	// "service install|uninstall|run [opções]", "verify-cab [arquivo]",
	// "repo-cache show|apply|remove", "selfservice whoami|catalog|request" (Aula 17.3) e
	// "app" (Aula 17.4).
	if len(args) > 0 {
		switch args[0] {
		case "identity":
			return runIdentity(args[1:], stdout, stderr)
		case "enroll":
			return runEnroll(args[1:], look, stdout, stderr, info.Version)
		case "install":
			return runInstall(args[1:], look, stdout, stderr, info.Version)
		case "activate":
			return activateOffline(args[1:], look, stdout, stderr)
		case "service":
			return runService(args[1:], look, stdout, stderr)
		case "verify-cab":
			return runVerifyCab(args[1:], look, stdout, stderr)
		case "isolamento": // docs/isolar.md: ver ou desfazer, por quem está no computador
			return runIsolation(args[1:], look, stdout, stderr)
		case "filevault": // docs/filevault.md: a chave nova, autorizada por quem está no Mac
			return runFileVault(args[1:], look, stdout, stderr)
		case "repo-cache":
			return runRepoCache(args[1:], stdout, stderr)
		case "selfservice":
			return runSelfService(args[1:], stdout, stderr)
		case "app":
			return runApp(args[1:], stdout, stderr)
		case "isca": // docs/isca.md: só o serviço do Linux o chama, para escrever na pasta das pessoas
			return runBait(args[1:], stderr)
		case "central-sistema": // a Central no menu e no início da sessão: só o serviço do Linux o chama
			return runCentralFiles(args[1:], stderr)
		case tempadmin.SystemArg:
			return runTempAdminFiles(args[1:], stderr)
		case "fora": // o intermediário do systemd-run com o SELinux ligado (internal/platform): só o serviço do Linux o chama
			return platform.Relay(args[1:], os.Stdin, os.Stdout, os.Stderr)
		case "fora-dentro":
			return platform.RelayInside(args[1:], os.Stdin, os.Stdout, os.Stderr)
		case "tela-auxiliar": // a Tela remota (docs/tela-remota.md): só o agente o abre
			return runScreenHelper(args[1:], os.Stdin, stdout, stderr)
		}
	}

	cfg, err := loadAgentConfig(args, look, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return exitOK
	}
	var usageErr *config.UsageError
	if errors.As(err, &usageErr) {
		// O pacote flag já mostrou a mensagem e a ajuda; não repetir.
		return exitConfig
	}
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: configuração inválida:\n%v\n", err)
		return exitConfig
	}
	if cfg.ShowVersion {
		fmt.Fprintf(stdout, "patchd-agent %s\n", info)
		return exitOK
	}

	logger, err := logging.New(stderr, cfg.LogLevel, cfg.LogFormat)
	if err != nil {
		// Não deveria acontecer: nível e formato já foram validados.
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitConfig
	}
	// Campos presentes em todas as linhas de log do agente.
	logger = logger.With("app", "patchd-agent", "version", info.Version)
	slog.SetDefault(logger)
	if why, _ := containerCheck(true); why != "" {
		logger.Warn("rodando dentro de container: o inventário e a busca descrevem a imagem e o host, não uma máquina", "evidence", why)
	}

	if cfg.Inventory {
		// JSON limpo em stdout; eventuais logs continuam em stderr.
		collector := inventory.New(platform.ExecRunner{})
		if err := printInventory(context.Background(), stdout, collector, info.Version); err != nil {
			logger.Error("falha na coleta do inventário", "error", err)
			return exitRuntime
		}
		return exitOK
	}
	if cfg.State {
		return printState(context.Background(), stdout)
	}
	if cfg.Scan {
		scanner := patch.New(platform.ExecRunner{Timeout: scanCommandTimeout})
		opts := patch.Options{OfflineCatalog: cfg.OfflineCatalog}
		if opts.OfflineCatalog == "" {
			// O catálogo que o serviço baixou do servidor (Windows), se houver.
			opts.OfflineCatalog = localOfflineCab(cfg.DataDir)
		}
		if err := printScan(context.Background(), stdout, scanner, opts, info.Version); err != nil {
			logger.Error("falha na busca de atualizações", "error", err)
			return exitRuntime
		}
		return exitOK
	}

	// Sem -inventory, -scan nem -state: o laço de check-in em primeiro plano, até o Ctrl+C.
	// Como serviço, o mesmo laço roda por "patchd-agent service run".
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return runLoop(ctx, logger, loopOptions{
		DataDir:        cfg.DataDir,
		ServerURL:      cfg.ServerURL,
		OfflineCatalog: cfg.OfflineCatalog,
		CAFile:         cfg.CAFile,
		Interval:       cfg.CheckinInterval,
		AllowContainer: allowContainer(look),
		NoTerminal:     cfg.NoTerminal,
		NoScreen:       cfg.NoScreen,
	})
}
