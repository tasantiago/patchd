package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/logging"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
)

// agentConfig é a configuração efetiva do agente, depois de aplicar padrão, ambiente e flags.
type agentConfig struct {
	OfflineInstall  bool
	ImageInstall    bool
	WaitEnroll      bool // install: recusado ou sem rede, o agente fica instalado, e o serviço se registra depois
	ServerURL       string
	DataDir         string
	CheckinInterval time.Duration
	LogLevel        string
	LogFormat       string
	OfflineCatalog  string // caminho do wsusscn2.cab (Windows); vazio = sem busca offline
	EnrollTokenFile string // arquivo com o token de enrollment (enroll e install)
	CAFile          string // CA do servidor (Aula 9.2); vazio = as CAs do sistema
	// NoTerminal: o agente recusa o terminal do administrador (docs/terminal.md). Fica na linha
	// de comando do serviço, que só um administrador da máquina muda: o servidor não alcança.
	NoTerminal bool
	// NoScreen: o agente recusa a Tela remota (docs/tela-remota.md), mesmo com a pergunta na
	// tela. Como o NoTerminal, fica na linha de comando do serviço.
	NoScreen bool
	// Relay (docs/rele.md): o relé na nuvem (host:porta) para registrar fora da rede.
	// Fica gravado no estado; depois, o servidor manda o dele no check-in.
	Relay       string
	ShowVersion bool
	Inventory   bool // coleta o inventário, imprime em JSON e sai
	Scan        bool // busca atualizações e histórico, imprime em JSON e sai
	State       bool // coleta rede e discos (Aula 12.1), imprime em JSON e sai
	// UserApp: o serviço põe o aplicativo da sessão para abrir no logon de
	// todos. false: tira (servidores, máquinas sem usuário).
	UserApp bool
	// AllowedSigners (Aula 20.5b, achado F1): no Windows, as únicas organizações (O= da
	// assinatura Authenticode) cujos instaladores o agente executa num job de terceiros.
	// Vazia: qualquer uma (o job ainda pode exigir a dele). A lista fica na linha de comando
	// do serviço, que só um administrador da máquina muda: o servidor não alcança.
	AllowedSigners []string
}

// loadAgentConfig monta a configuração com a precedência flag > variável de ambiente > padrão
// e valida o resultado. A ajuda (-h) e os erros de flag são escritos em usage.
func loadAgentConfig(args []string, look config.Lookup, usage io.Writer) (agentConfig, error) {
	var cfg agentConfig

	// Duração vinda do ambiente: o erro só vale se a flag não for informada.
	envInterval, errInterval := config.Duration(look, "PATCHD_CHECKIN_INTERVAL", time.Hour)
	envUserApp, errUserApp := config.Bool(look, "PATCHD_USER_APP", true)

	fs := flag.NewFlagSet("patchd-agent", flag.ContinueOnError)
	fs.BoolVar(&cfg.OfflineInstall, "offline", false, "install: instala sem contato com o servidor; registra em segundo plano")
	fs.BoolVar(&cfg.ImageInstall, "image", false, "install -offline: aguarda activate depois do Sysprep antes de registrar")
	fs.BoolVar(&cfg.WaitEnroll, identity.WaitEnrollFlag, false, "install: se o servidor recusar o token ou não responder, instala assim mesmo; o serviço se registra quando puder")
	fs.SetOutput(usage)
	config.SetUsage(fs)
	fs.StringVar(&cfg.ServerURL, "server", config.String(look, "PATCHD_SERVER_URL", ""),
		"URL do patchd-server, ex.: https://patchd.exemplo:8443 (env PATCHD_SERVER_URL)")
	fs.StringVar(&cfg.DataDir, "data-dir", config.String(look, "PATCHD_DATA_DIR", platform.DataDir()),
		"pasta de dados do agente (env PATCHD_DATA_DIR)")
	fs.DurationVar(&cfg.CheckinInterval, "checkin-interval", envInterval,
		"intervalo entre check-ins, ex.: 30m ou 1h (env PATCHD_CHECKIN_INTERVAL)")
	fs.StringVar(&cfg.LogLevel, "log-level", config.String(look, "PATCHD_LOG_LEVEL", "info"),
		"nível de log: debug, info, warn ou error (env PATCHD_LOG_LEVEL)")
	fs.StringVar(&cfg.LogFormat, "log-format", config.String(look, "PATCHD_LOG_FORMAT", "json"),
		"formato de log: json ou text (env PATCHD_LOG_FORMAT)")
	fs.StringVar(&cfg.OfflineCatalog, "offline-cab", config.String(look, "PATCHD_OFFLINE_CAB", ""),
		"caminho do wsusscn2.cab para a busca offline no Windows (env PATCHD_OFFLINE_CAB)")
	fs.StringVar(&cfg.EnrollTokenFile, "enroll-token-file", config.String(look, "PATCHD_ENROLL_TOKEN_FILE", ""),
		"arquivo com o token de enrollment, usado por enroll e install (env PATCHD_ENROLL_TOKEN_FILE)")
	fs.StringVar(&cfg.CAFile, "ca-file", config.String(look, "PATCHD_CA_FILE", ""),
		"certificado da CA do servidor, em PEM; com ele, o agente confia só nessa CA (env PATCHD_CA_FILE)")
	fs.StringVar(&cfg.Relay, "relay", config.String(look, "PATCHD_RELAY", ""),
		"install e enroll fora da rede: o relé na nuvem, host:porta, ex.: 203.0.113.10:8443 (env PATCHD_RELAY)")
	fs.BoolVar(&cfg.UserApp, "user-app", envUserApp,
		"abre o aplicativo da sessão no logon (Central no Windows, padronização nos três sistemas); -user-app=false tira (env PATCHD_USER_APP)")
	var signers string
	fs.StringVar(&signers, "allowed-signers", config.String(look, "PATCHD_ALLOWED_SIGNERS", ""),
		"Windows: organizações aceitas na assinatura dos instaladores de terceiros, separadas por ponto e vírgula, "+
			"ex.: \"Google LLC;Mozilla Corporation\" (env PATCHD_ALLOWED_SIGNERS; no install, use a flag: ela fica no serviço)")
	fs.BoolVar(&cfg.NoTerminal, "no-terminal", false,
		"recusa o terminal do administrador (comandos digitados no painel); no install, a opção fica no serviço")
	fs.BoolVar(&cfg.NoScreen, "no-tela", false,
		"recusa a Tela remota (ver ou controlar a tela pelo painel); no install, a opção fica no serviço")
	fs.BoolVar(&cfg.ShowVersion, "version", false, "mostra a versão e sai")
	fs.BoolVar(&cfg.Inventory, "inventory", false, "coleta o inventário, imprime em JSON na saída padrão e sai")
	fs.BoolVar(&cfg.Scan, "scan", false, "busca atualizações faltantes e o histórico, imprime em JSON na saída padrão e sai")
	fs.BoolVar(&cfg.State, "state", false, "coleta rede e discos (o que vai em cada check-in), imprime em JSON na saída padrão e sai")

	if err := fs.Parse(args); err != nil {
		// O pacote flag já escreveu a mensagem e a ajuda em usage.
		return cfg, &config.UsageError{Err: err}
	}
	if cfg.ShowVersion {
		return cfg, nil
	}

	// Quais flags foram informadas explicitamente na linha de comando.
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })

	// Junta todos os problemas, para o operador corrigir tudo de uma vez.
	var problems []error
	// O pacote flag para de ler flags no primeiro argumento que não é flag;
	// argumentos sobrando indicam flags que foram ignoradas.
	if fs.NArg() > 0 {
		problems = append(problems, fmt.Errorf("argumentos não reconhecidos: %q (flags depois deles são ignoradas)", fs.Args()))
	}
	if modes := btoi(cfg.Inventory) + btoi(cfg.Scan) + btoi(cfg.State); modes > 1 {
		problems = append(problems, errors.New("use só um de -inventory, -scan e -state"))
	}
	if list, err := parseSigners(signers); err != nil {
		problems = append(problems, fmt.Errorf("-allowed-signers/PATCHD_ALLOWED_SIGNERS: %w", err))
	} else {
		cfg.AllowedSigners = list
	}
	if cfg.OfflineCatalog != "" && !filepath.IsAbs(cfg.OfflineCatalog) {
		problems = append(problems, fmt.Errorf("-offline-cab/PATCHD_OFFLINE_CAB: o caminho precisa ser absoluto (recebido %q)", cfg.OfflineCatalog))
	}
	if cfg.Relay != "" {
		if err := protocol.CheckRelayAddr(cfg.Relay); err != nil {
			problems = append(problems, fmt.Errorf("-relay/PATCHD_RELAY: %w", err))
		}
	}
	if cfg.CAFile != "" && !filepath.IsAbs(cfg.CAFile) {
		problems = append(problems, fmt.Errorf("-ca-file/PATCHD_CA_FILE: o caminho precisa ser absoluto (recebido %q)", cfg.CAFile))
	}
	if errInterval != nil && !given["checkin-interval"] {
		problems = append(problems, errInterval)
	}
	if errUserApp != nil && !given["user-app"] {
		problems = append(problems, errUserApp)
	}
	if cfg.CheckinInterval < time.Minute {
		problems = append(problems, fmt.Errorf("-checkin-interval/PATCHD_CHECKIN_INTERVAL: mínimo de 1m (recebido %s)", cfg.CheckinInterval))
	}
	if cfg.ServerURL != "" {
		if err := validateServerURL(cfg.ServerURL); err != nil {
			problems = append(problems, err)
		}
	}
	if !filepath.IsAbs(cfg.DataDir) {
		problems = append(problems, fmt.Errorf("-data-dir/PATCHD_DATA_DIR: o caminho precisa ser absoluto (recebido %q)", cfg.DataDir))
	}
	if err := logging.Check(cfg.LogLevel, cfg.LogFormat); err != nil {
		problems = append(problems, err)
	}
	return cfg, errors.Join(problems...)
}

// validateServerURL exige https (RNF-05). http só é aceito para o próprio host, em desenvolvimento.
// A URL recusada nunca é repetida na mensagem quando contém credenciais.
func validateServerURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return errors.New("-server/PATCHD_SERVER_URL: URL inválida")
	}
	if u.User != nil {
		return errors.New("-server/PATCHD_SERVER_URL: não inclua usuário ou senha na URL")
	}
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		host := u.Hostname()
		if host == "localhost" {
			return nil
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("-server/PATCHD_SERVER_URL: http só é permitido para localhost; use https (recebido %q)", raw)
	default:
		return fmt.Errorf("-server/PATCHD_SERVER_URL: esquema %q não suportado; use https", u.Scheme)
	}
}

func btoi(b bool) int {
	if b {
		return 1
	}
	return 0
}

// parseSigners lê a lista de organizações: separadas por ";", sem espaços nas pontas, sem
// repetição. Os limites são os do estado que vai ao servidor (protocol.MaxAllowedSigners).
func parseSigners(s string) ([]string, error) {
	out := []string{}
	for _, part := range strings.Split(s, ";") {
		part = strings.TrimSpace(part)
		if part == "" || slices.Contains(out, part) {
			continue
		}
		if len(part) > protocol.MaxSignerText || strings.ContainsFunc(part, func(r rune) bool { return !unicode.IsPrint(r) }) {
			return nil, fmt.Errorf("organização inválida %q (texto visível, até %d bytes)", part, protocol.MaxSignerText)
		}
		out = append(out, part)
	}
	if len(out) > protocol.MaxAllowedSigners {
		return nil, fmt.Errorf("%d organizações (máximo %d)", len(out), protocol.MaxAllowedSigners)
	}
	return out, nil
}
