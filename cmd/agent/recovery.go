package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/agent"
	"github.com/tasantiago/patchd/internal/buildinfo"
	"github.com/tasantiago/patchd/internal/config"
	"github.com/tasantiago/patchd/internal/credential"
	"github.com/tasantiago/patchd/internal/logging"
	"github.com/tasantiago/patchd/internal/platform"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/recovery"
)

// A recuperação do agente (docs/recuperacao.md). Um segundo componente, visível e com nome próprio, olha se o agente está funcionando e o põe de volta: um
// serviço no Windows, um temporizador do systemd no Linux, um LaunchDaemon no Mac. O programa dele é o próprio agente, noutro lugar: a cópia guarda a última
// versão que falou com o servidor, e serve tanto para devolver o arquivo que sumiu quanto para desfazer uma versão nova que não fica de pé.

const (
	recoveryName = "patchd-recovery"
	recoveryText = "Mantém o agente patchd funcionando: se ele for parado ou apagado sem querer, volta a iniciá-lo. Para uma pausa: patchd-agent service pause."
	// recoveryMark: quando a recuperação foi posta neste computador. Quem a apaga não a vê voltar na mesma hora.
	recoveryMark  = "recuperacao-posta"
	recoveryAgain = 24 * time.Hour
	recoveryCheck = 6 * time.Hour
	sendAgain     = 10 * time.Minute // sem o servidor, a recuperação não insiste a cada olhada
)

// recoveryArgs são as opções da recuperação: as do agente, que ela usa para criar o serviço de novo.
func recoveryArgs(args []string) []string {
	return append([]string{"service", "recovery"}, args...)
}

// newKeeper: args são as opções do serviço do agente.
func newKeeper(cfg agentConfig, args []string, logger *slog.Logger, every time.Duration) *recovery.Keeper {
	return &recovery.Keeper{
		Host: newRecoveryHost(cfg, args), Mine: buildinfo.Get().Version, Dir: cfg.DataDir, Every: every, Now: time.Now,
		Sleep: func(ctx context.Context, d time.Duration) {
			select {
			case <-ctx.Done():
			case <-time.After(d):
			}
		},
		Lock: func() (func(), bool, error) {
			unlock, err := platform.TryLock(filepath.Join(cfg.DataDir, installLockFile))
			if errors.Is(err, platform.ErrLocked) {
				return nil, false, nil
			}
			return unlock, err == nil, err
		},
		Log: func(msg string, a ...any) { logger.Info(msg, a...) },
	}
}

// recoveryStep olha uma vez, conserta se for o caso, e conta ao servidor o que ele ainda não sabe.
func recoveryStep(ctx context.Context, k *recovery.Keeper, cfg agentConfig, logger *slog.Logger) error {
	if identityLost(cfg.DataDir) { // o agente sai na hora, com qualquer versão: pô-lo de volta não adianta, e a culpa não é da versão nova
		lostOnce.Do(func() {
			logger.Warn("este computador não tem mais a credencial, e só o instalador a traz de volta (docs/recuperacao.md)", "data_dir", cfg.DataDir)
		})
		return nil
	}
	news, err := k.Step(ctx)
	if err != nil {
		return err
	}
	if len(news) == 0 {
		return nil
	}
	if now := k.Now(); now.Before(k.Quiet) && k.Quiet.Sub(now) <= sendAgain {
		return nil
	}
	if err := sendRecovery(ctx, cfg, news, logger); err != nil {
		k.Quiet = k.Now().Add(sendAgain)
		if no := (*agent.RejectedError)(nil); errors.As(err, &no) && no.Status == http.StatusUnprocessableEntity { // o relógio daqui estava errado, por exemplo: mandar de novo não muda a resposta
			logger.Warn("o servidor não aceita o que houve; fica só neste log", "ocorrencias", news, "erro", err)
			return k.Told(news)
		}
		logger.Info("o servidor ainda não sabe; fica para a próxima", "ocorrencias", len(news), "erro", err)
		return nil
	}
	return k.Told(news)
}

var lostOnce sync.Once // no Windows ela olha a cada minuto, e o log não precisa disso

// identityLost: não há credencial que sirva, nem registro à espera.
func identityLost(dir string) bool {
	_, err := credential.Load(dir)
	return (errors.Is(err, credential.ErrNotEnrolled) || errors.Is(err, credential.ErrDamaged)) && !waitingToEnroll(dir)
}

func sendRecovery(ctx context.Context, cfg agentConfig, news []protocol.RecoveryIncident, logger *slog.Logger) error {
	cred, err := credential.Load(cfg.DataDir)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	client := agent.NewClient(cred.ServerURL, cred.Credential, buildinfo.Get().Version)
	rt, _, err := agentTransport(cfg.CAFile)
	if err != nil {
		return err
	}
	if rt != nil {
		client.HTTP.Transport = rt
	}
	route := agent.NewRoute(logger)
	route.SetRelay(agent.SavedRelay(cfg.DataDir))
	client.HTTP.Transport = route.Wrap(client.HTTP.Transport)
	route.Choose(ctx, cred.ServerURL)
	return client.SendRecovery(ctx, protocol.RecoveryReport{Incidents: news})
}

// runRecovery é o "service recovery": só o serviço de recuperação o chama.
func runRecovery(args []string, look config.Lookup, stderr io.Writer) int {
	cfg, err := loadAgentConfig(args, look, stderr)
	if err != nil {
		fmt.Fprintf(stderr, "patchd-agent: configuração inválida: %v\n", err)
		return exitConfig
	}
	if !requireAdmin(stderr) {
		return exitRuntime
	}
	if _, err := os.Stat(cfg.DataDir); err != nil { // sem a pasta não há credencial, e o agente não teria com quem falar
		fmt.Fprintf(stderr, "patchd-agent: pasta de dados: %v\n", err)
		return exitRuntime
	}
	out, closeLog, err := recoveryLog(cfg.DataDir, stderr)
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
	return recoveryLoop(logger.With("app", recoveryName, "version", buildinfo.Get().Version), cfg, args)
}

// heartbeat é o sinal de vida do serviço.
type heartbeat struct {
	mu     sync.Mutex
	dir    string
	alive  recovery.Alive
	logger *slog.Logger
	failed bool
}

func newHeartbeat(ctx context.Context, dir string, logger *slog.Logger) *heartbeat {
	h := &heartbeat{dir: dir, logger: logger}
	if err := recovery.Started(dir, buildinfo.Get().Version, time.Now().UTC()); err != nil {
		logger.Warn("sinal de vida", "error", err)
	}
	h.alive, _ = recovery.ReadAlive(dir)
	h.alive.Version = buildinfo.Get().Version
	context.AfterFunc(ctx, func() { h.Leaving(ctx) })
	return h
}

// Leaving: o sistema pediu a parada. Chamado assim que ela é pedida, porque o fim pode não chegar, e de novo no fim, porque o processo pode acabar antes.
func (h *heartbeat) Leaving(ctx context.Context) {
	if ctx.Err() != nil {
		h.set(func(a *recovery.Alive) { a.Stopped = true })
	}
}

func (h *heartbeat) set(f func(*recovery.Alive)) {
	h.mu.Lock()
	defer h.mu.Unlock()
	f(&h.alive)
	err := recovery.WriteAlive(h.dir, h.alive)
	if err != nil && !h.failed {
		h.logger.Warn("sinal de vida", "error", err)
	}
	h.failed = err != nil
}

// Next: At continua sendo a hora da partida, que é o que diz se ela durou.
func (h *heartbeat) Next(t time.Time) { h.set(func(a *recovery.Alive) { a.Next = t.UTC() }) }

func (h *heartbeat) Good() { h.set(func(a *recovery.Alive) { a.Short = 0 }) }

// recoveryGuard cuida, do lado do agente, para que a recuperação exista e guarde uma versão que funciona.
type recoveryGuard struct {
	dir    string
	args   []string
	logger *slog.Logger
	now    func() time.Time
	// O sistema: exists: a recuperação está no computador; current: com esta versão e estas opções, e ligada.
	state   func(args []string) (exists, current bool, err error)
	install func(args []string) error
	remove  func() error
	mu      sync.Mutex
	checked time.Time // quando estava tudo certo
}

func newRecoveryGuard(dir string, args []string, logger *slog.Logger) *recoveryGuard {
	return &recoveryGuard{dir: dir, args: args, logger: logger, now: time.Now, state: recoveryState, install: installRecovery, remove: removeRecovery}
}

// Started: na partida, só se ela não existe. A cópia de uma versão anterior fica até esta provar que funciona.
func (g *recoveryGuard) Started() { g.sync(false) }

// CheckedIn: o servidor respondeu, então esta versão funciona, e é ela que passa a ser guardada.
func (g *recoveryGuard) CheckedIn(off bool) {
	if off != recovery.Off(g.dir) {
		if err := recovery.SetOff(g.dir, off); err != nil {
			g.logger.Warn("recuperação do agente", "error", err)
		}
	}
	g.mu.Lock()
	recent := !off && !g.checked.IsZero() && g.now().Sub(g.checked).Abs() < recoveryCheck
	g.mu.Unlock()
	if !recent { // conferir lê os dois executáveis inteiros: não a cada check-in
		g.sync(true)
	}
}

func (g *recoveryGuard) sync(good bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	exists, current, err := g.state(g.args)
	if err != nil {
		g.logger.Warn("recuperação do agente", "error", err)
		return
	}
	switch _, paused := recovery.Paused(g.dir, g.now()); {
	case recovery.Off(g.dir):
		if exists {
			if err := g.remove(); err != nil {
				g.logger.Warn("tirar a recuperação do agente", "error", err)
				return
			}
			_ = os.Remove(filepath.Join(g.dir, recoveryMark))
			g.logger.Info("recuperação do agente desligada pelo servidor")
		}
		return
	case current:
		g.checked = g.now()
		return
	case paused, exists && !good, !exists && g.recent():
		return
	}
	if err := g.install(g.args); err != nil {
		g.logger.Warn("pôr a recuperação do agente", "error", err)
	} else {
		g.logger.Info("recuperação do agente pronta", "nova", !exists)
	}
	if err := os.WriteFile(filepath.Join(g.dir, recoveryMark), nil, 0o600); err != nil {
		g.logger.Warn("recuperação do agente", "error", err)
	}
}

// recent: ela foi posta há pouco e sumiu. Alguém a tirou, ou o antivírus: volta uma vez por dia.
func (g *recoveryGuard) recent() bool {
	fi, err := os.Stat(filepath.Join(g.dir, recoveryMark))
	return err == nil && g.now().Sub(fi.ModTime()).Abs() < recoveryAgain
}

// runPause: "service pause [tempo]" e "service resume".
func runPause(args []string, look config.Lookup, stdout, stderr io.Writer) int {
	if !requireAdmin(stderr) {
		return exitRuntime
	}
	dir := config.String(look, "PATCHD_DATA_DIR", platform.DataDir())
	if args[0] == "resume" {
		if err := recovery.Resume(dir); err != nil {
			fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
			return exitRuntime
		}
		fmt.Fprintln(stdout, "a pausa acabou: se o agente parar, ele volta sozinho")
		return exitOK
	}
	d := 2 * time.Hour
	if len(args) > 1 {
		var err error
		if d, err = pauseTime(args[1]); err != nil || len(args) > 2 {
			fmt.Fprintf(stderr, "patchd-agent: tempo da pausa: use 30m, 2h ou 3d, até %d dias\n", recovery.MaxPause/(24*time.Hour))
			return exitConfig
		}
	}
	until := time.Now().Add(d)
	if err := recovery.Pause(dir, until); err != nil {
		fmt.Fprintf(stderr, "patchd-agent: %v\n", err)
		return exitRuntime
	}
	fmt.Fprintf(stdout, "até %s, o agente que for parado neste computador fica parado. Para voltar antes: patchd-agent service resume\n", until.Format("02/01/2006 15:04"))
	return exitOK
}

func pauseTime(s string) (time.Duration, error) {
	d, err := time.ParseDuration(s)
	if n, ok := strings.CutSuffix(s, "d"); ok {
		var days int
		days, err = strconv.Atoi(n)
		if days > 1000 {
			err = errors.New("tempo demais")
		}
		d = time.Duration(days) * 24 * time.Hour
	}
	if err == nil && (d < time.Minute || d > recovery.MaxPause) {
		err = errors.New("fora do limite")
	}
	return d, err
}
