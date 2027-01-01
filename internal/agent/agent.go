package agent

import (
	"context"
	"crypto/ed25519"
	"errors"
	"log/slog"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/tasantiago/patchd/internal/cmdexec"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/safego"
)

// maxClockSkew: diferença de relógio a partir da qual o agente avisa no log.
const maxClockSkew = 5 * time.Minute

// Agent é o laço de check-in. A cada ciclo: envia a busca pendente (se houver), faz o
// check-in com o hash do inventário (e só envia o inventário se o servidor não o tiver),
// e faz a busca de atualizações quando ela estiver devida.
type Agent struct {
	Client    *Client
	Inventory func(context.Context) (protocol.InventoryReport, error)
	Scan      func(context.Context) protocol.PatchScanReport
	// State coleta rede e discos para o check-in (Aula 12.1). nil: o check-in vai sem.
	State     func(context.Context) protocol.MachineState
	DataDir   string
	Interval  time.Duration // entre check-ins (RNF-03: 1 h)
	ScanEvery time.Duration // entre buscas (RNF-03: 24 h)
	Logger    *slog.Logger
	// Update recebe a versão oferecida no check-in (Aula 5.4); nil: o agente não se atualiza.
	Update func(ctx context.Context, version string)
	// OfflineCatalog recebe o catálogo offline anunciado no check-in (Aula 6.6), antes da
	// busca: uma busca devida neste ciclo já usa o arquivo novo. Devolve true quando um
	// catálogo novo ficou pronto: a busca sai neste ciclo, sem esperar as 24 h (na Patch
	// Tuesday, a busca da véspera não mostra a atualização do mês, e a Central não a oferece
	// até a busca seguinte). nil: anúncio ignorado.
	OfflineCatalog func(ctx context.Context, adv protocol.OfflineCatalog) bool
	// MicrosoftFallback recebe, a cada check-in, se a fonte reserva do Windows (a Microsoft)
	// está ligada no servidor; a busca seguinte usa. Nil: ignora.
	MicrosoftFallback func(enabled bool)
	// RepoCache recebe, a cada check-in, o cache de repositórios anunciado (nil: o servidor
	// não anuncia, e a configuração gravada antes deve sair). nil: o agente não mexe nisso.
	RepoCache func(ctx context.Context, adv *protocol.RepoCache)
	// MachineID e JobKey conferem os jobs (Aula 8.1): o job tem de ser desta máquina e
	// assinado pela chave de jobs embutida no build. JobKey nil: todo job é recusado.
	MachineID string
	JobKey    ed25519.PublicKey
	// JobKeyNext (Aula 20.7): a chave de jobs seguinte, aceita junto com a atual. nil: só a atual.
	JobKeyNext ed25519.PublicKey
	// Install aplica os pacotes de um job update (Aula 8.4). nil: o agente recusa esses
	// jobs (Windows e macOS, por enquanto). Erro com jobs.ErrNotPending vira "rejeitado".
	Install func(ctx context.Context, jobID int64, pkgs []jobs.Package) (string, error)
	// RebootStatus e Restart atendem o job reboot (Aula 8.6): o primeiro diz se há
	// reinício pendente e a hora do último boot; o segundo agenda o reinício com aviso aos
	// usuários. Restart nil: o agente recusa esses jobs.
	RebootStatus func(ctx context.Context) (protocol.RebootStatus, error)
	Restart      func(ctx context.Context, jobID int64, delay time.Duration) error
	// RestartAsked atende o reinício que a TI pediu sem haver um pendente (docs/macos.md, só no macOS): avisa, fecha os
	// programas com educação e desiste se houver algo por salvar. nil: o agente recusa. jobs.ErrRefused vira "rejeitado".
	RestartAsked func(ctx context.Context, jobID int64, delay time.Duration, force bool) error
	// RestartInto atende o reinício que para numa tela (jobs.RebootIntoBIOS...), e StayOut desfaz o recado à placa quando esse reinício é cancelado:
	// sem isso, o próximo, por outro motivo, pararia nela. nil: o agente recusa.
	RestartInto func(ctx context.Context, jobID int64, delay time.Duration, into string) error
	StayOut     func(ctx context.Context, into string) error
	// RestartHeld: por que o reinício marcado foi cancelado pelo próprio agente; "" se não foi. Lê-se uma vez.
	RestartHeld func() string
	// AbortRestart cancela o reinício agendado (Aula 17.6): com dois pedidos, vale o mais
	// cedo. nil: o segundo pedido é recusado, como antes.
	AbortRestart func(ctx context.Context) error
	// SaveServerURL grava o endereço novo do servidor na credencial (job server_url, Aula
	// 9.2). nil: o agente recusa esses jobs.
	SaveServerURL func(url string) error
	// ThirdParty executa o job thirdparty (Aula 14.4): baixa, confere e instala um programa
	// de terceiros. nil: o agente recusa esses jobs (só o Windows instala). Erro com
	// jobs.ErrRefused vira "rejeitado" (nada foi executado).
	ThirdParty func(ctx context.Context, jobID int64, p jobs.ThirdPartyParams) (string, error)
	// Uninstall remove um programa em silêncio (job desinstalar). nil: o agente recusa esses
	// jobs. jobs.ErrRefused vira "rejeitado"; jobs.ErrRetry, "adiado".
	Uninstall func(ctx context.Context, jobID int64, p jobs.UninstallParams) (string, error)
	// AddProgram instala um programa dos repositórios do Linux (job instalar). nil: o agente recusa
	// esses jobs. Os erros valem como os de Uninstall.
	AddProgram func(ctx context.Context, jobID int64, p jobs.InstallParams) (string, error)
	// WinUpdate instala atualizações do Windows pelo WUA (job windows_update, Aula 16.1).
	// nil: o agente recusa esses jobs (só o Windows). Erro com jobs.ErrNotPending vira
	// "rejeitado"; com jobs.ErrRetry, "adiado". Nunca reinicia.
	WinUpdate func(ctx context.Context, jobID int64, p jobs.WinUpdateParams) (string, error)
	// MacUpdate recebe a encomenda de uma atualização da Apple (job macos_update, internal/macupdate,
	// docs/macos.md) e volta logo: o andamento vai no estado. nil: o agente recusa (só o macOS). Erro com
	// jobs.ErrNotPending ou jobs.ErrRefused vira "rejeitado".
	MacUpdate func(ctx context.Context, jobID int64, p jobs.MacUpdateParams) (string, error)
	// Script executa o job script (Aula 23.8): baixa o bundle (ZIP), confere o SHA-256,
	// extrai e roda o ponto de entrada. nil: o agente recusa esses jobs. Erro com
	// jobs.ErrRefused vira "rejeitado" (nada foi executado na máquina).
	Script func(ctx context.Context, jobID int64, p jobs.ScriptParams) (string, error)
	// BIOSPassword grava a senha de administrador da BIOS (job bios_password, Aula 21.5).
	// nil: o agente recusa esses jobs. Erro com jobs.ErrRefused vira "rejeitado" (a BIOS não
	// foi tocada); com bioswrite.ErrUncertain, "falhou" com o detalhe jobs.BIOSUncertain.
	BIOSPassword func(ctx context.Context, jobID int64, p jobs.BIOSPasswordParams) (string, error)
	// BIOSSettings altera configurações da BIOS da lista fechada (job bios_settings,
	// docs/bios-config.md). nil: o agente recusa esses jobs. Erro com jobs.ErrRefused vira
	// "rejeitado" (a BIOS não foi tocada); outro erro, "falhou", com uma linha por configuração.
	BIOSSettings func(ctx context.Context, jobID int64, p jobs.BIOSSettingsParams) (string, error)
	// BIOSBoot reordena a inicialização da placa (job bios_boot, docs/bios-inicializacao.md). nil: o agente recusa esses jobs. Erro com jobs.ErrRefused
	// vira "rejeitado" (a placa não foi tocada).
	BIOSBoot func(ctx context.Context, jobID int64, p jobs.BIOSBootParams) (string, error)
	// WakeOnLAN manda o pacote mágico para acordar outra máquina da mesma sub-rede (job
	// wake_on_lan, docs/wake-on-lan.md, Aula 22.2). nil: o agente recusa esses jobs. Erro
	// com jobs.ErrRefused vira "rejeitado" (nada saiu pela rede).
	WakeOnLAN func(ctx context.Context, p jobs.WakeOnLANParams) (string, error)
	// Cleanup faz a limpeza de temporários (internal/cleanup). nil: o agente recusa.
	Cleanup func(ctx context.Context, p jobs.CleanupParams) (string, error)
	// Command roda o comando do terminal do administrador (docs/terminal.md). nil: o terminal
	// está desligado nesta máquina (-no-terminal) e o job é recusado.
	Command func(ctx context.Context, p jobs.CommandParams) (cmdexec.Result, error)
	// Message mostra o recado da TI na tela e diz a quem (docs/mensagem.md); nil: recusa o job.
	Message func(ctx context.Context, p jobs.MessageParams) (who string, err error)
	// TerminalAsk (docs/terminal.md, "Pelo Telegram, com a permissão do usuário") mostra o
	// pedido do suporte na tela de quem está logado e devolve quem respondeu e se permitiu.
	// nil (fora do Windows, ou com o terminal desligado): o agente recusa o job
	// terminal-pergunta. A permissão dada fica só na memória do agente, até o prazo.
	TerminalAsk func(ctx context.Context, p jobs.TerminalAskParams) (who string, allowed bool, err error)
	consentMu   sync.Mutex
	consents    map[string]time.Time // permissão (sessão) → até quando vale
	// Shutdown agenda o desligar (Aula 22.3) para daqui a jobs.ShutdownDelay; nil: o sistema
	// não desliga pelo patchd (o job é recusado). LoggedUsers diz quem está conectado: com
	// alguém, o agente não desliga.
	Shutdown    func(ctx context.Context, jobID int64) error
	LoggedUsers func(ctx context.Context) ([]protocol.LoggedUser, error)
	// Alive guarda até quando o agente deve dar outro sinal de vida, e CheckedIn sabe que o servidor respondeu (docs/recuperacao.md). nil: ninguém vigia.
	Alive     func(next time.Time)
	CheckedIn func(noRecovery bool)
	due       atomic.Pointer[time.Time]
	asking    atomic.Pointer[protocol.TalkAsk]  // a pergunta que está na tela agora (talk.go)
	talk      atomic.Pointer[protocol.TalkCall] // a conversa que espera quem está na tela (talk.go)
	// Query responde as perguntas ao parque (internal/sensor). nil: o agente recusa.
	Query func(ctx context.Context, p jobs.QueryParams) jobs.QueryAnswer
	// Diagnose faz o diagnóstico da máquina para o atendimento (internal/diag,
	// docs/diagnostico.md): só leitura. nil: o agente recusa o job.
	Diagnose func(ctx context.Context) protocol.Diagnosis
	// QuickFix faz uma correção rápida do catálogo fechado (internal/quickfix,
	// docs/correcoes-rapidas.md). nil: o agente recusa. jobs.ErrRefused vira "rejeitado".
	QuickFix func(ctx context.Context, p jobs.QuickFixParams) (string, error)
	// BaitPolicy recebe a política das iscas em cada check-in (internal/bait, docs/isca.md). nil: o
	// agente não as põe.
	BaitPolicy func(p *protocol.BaitPolicy)
	// PenDrivePolicy liga e desliga a anotação dos discos USB em cada check-in (docs/pen-drives.md). nil: o
	// agente não anota.
	PenDrivePolicy func(on bool)
	// LocalAdmin troca a senha do administrador de fábrica do Windows (internal/localadmin,
	// docs/admin-local.md). nil: o agente recusa. jobs.ErrRefused vira "rejeitado".
	LocalAdmin func(ctx context.Context, jobID int64, p jobs.LocalAdminParams) (string, error)
	// LocalAdminOn liga a conta de fábrica do Windows durante um atendimento (docs/admin-local.md). nil: o agente recusa.
	LocalAdminOn func(ctx context.Context, jobID int64, p jobs.LocalAdminOnParams) (string, error)
	// TempAdmin põe alguém no grupo de administradores por um tempo, ou o tira (internal/tempadmin,
	// docs/admin-temporario.md). nil: o agente recusa.
	TempAdmin func(ctx context.Context, jobID int64, p jobs.TempAdminParams) (string, error)
	// FileVault liga o FileVault de um Mac ou cuida da chave dele (internal/filevault, docs/filevault.md). nil: o agente recusa.
	FileVault func(ctx context.Context, jobID int64, p jobs.FileVaultParams) (string, error)
	// Isolate isola a máquina da rede ou a devolve (internal/isolate, docs/isolar.md). nil: o agente
	// recusa o job. jobs.ErrRefused vira "rejeitado".
	Isolate func(ctx context.Context, jobID int64, p jobs.IsolateParams) (string, error)

	// Watch: a sentinela de desempenho e de mudanças (docs/monitoramento.md). nil: sem
	// amostras de desempenho e sem check-in antecipado por mudança.
	Watch     *Watch
	watchOnce sync.Once
	// stuckState: a coleta do estado que passou do prazo e ainda não voltou (hostState).
	stuckState chan *protocol.MachineState
	ws         *watchState
	// wakeReason: o motivo do check-in antecipado (vai no check-in, para o log do servidor).
	wakeReason atomic.Value
	// serverEvery: o intervalo de check-in mandado pelo servidor, em minutos; 0: Interval.
	serverEvery atomic.Int64

	// ProgramOpen diz se algum dos executáveis está rodando, em qualquer sessão ("tentar
	// assim que fechar"). nil: o job adiado por programa aberto espera a nova tentativa da
	// campanha, de hora em hora.
	ProgramOpen func(names []string) (bool, error)
	blockedOnce sync.Once
	bs          *blockedState
	// InCall diz se há reunião (microfone ou câmera em uso) agora, para o "não atrapalhar"
	// (docs/nao-atrapalhar.md). nil: o agente não espera reunião nem anuncia que sabe.
	InCall func() bool
	qs     quietState
	// DesktopShortcuts mantém os atalhos na área de trabalho de todos os usuários que o
	// servidor manda no check-in (só Windows). nil: não mantém.
	DesktopShortcuts func(ctx context.Context, list protocol.DesktopShortcuts)
	// ScreenJob executa o job tela (docs/tela-remota.md): pergunta a quem está na máquina e,
	// com o sim, mantém a sessão em segundo plano. nil: o agente recusa (fora do Windows, ou
	// instalado com -no-tela).
	ScreenJob func(ctx context.Context, p jobs.ScreenParams) (string, error)
	// NeighborsOn recebe o liga/desliga dos vizinhos do check-in (docs/vizinhos.md) e se o
	// servidor entende o detalhe (CheckinResponse.NeighborDetail). nil: o agente não manda vizinhos.
	NeighborsOn func(ctx context.Context, resp protocol.CheckinResponse)
	// NeighborsJob executa o job vizinhos (a varredura da rede da máquina). nil: recusa.
	NeighborsJob func(ctx context.Context) (string, error)
	// Route (docs/rele.md): direto ou pelo relé. nil: sempre direto. O transporte do Client
	// precisa ser o Route.Wrap para o relé valer.
	Route *Route
	// Canal em tempo real: ligado pelo check-in (CheckinResponse.Channel).
	channelOn   atomic.Bool
	channelOnce sync.Once
	channelKick chan struct{}

	// wake antecipa o próximo check-in (Aula 17.3): um pedido do autoatendimento aceito
	// não espera a próxima hora. Capacidade 1: vários pedidos juntos dão um check-in só.
	wakeOnce sync.Once
	wake     chan struct{}
	// clientMu protege o endereço do Client, que o job server_url troca, das chamadas do
	// autoatendimento, que vêm de outra goroutine.
	clientMu sync.RWMutex

	// Injetáveis nos testes.
	now   func() time.Time
	sleep func(context.Context, time.Duration) error
	rand  randFn
}

// outcome é o resultado de um ciclo, e decide a espera até o próximo.
type outcome int

const (
	outcomeOK           outcome = iota
	outcomeTransient            // rede ou servidor fora: nova tentativa com espera crescente
	outcomeUnauthorized         // credencial recusada: espera normal, sem insistir
	outcomeRejected             // conteúdo recusado: espera normal; o próximo ciclo coleta de novo
)

func (a *Agent) defaults() {
	if a.now == nil {
		a.now = time.Now
	}
	if a.sleep == nil {
		a.sleep = sleepCtx
	}
	if a.rand == nil {
		a.rand = rand.Int64N
	}
}

// sleepCtx espera d ou até o contexto acabar (SIGTERM, Ctrl+C).
func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// MinWakeGap: o check-in antecipado nunca vem antes disso depois do anterior. Um job criado
// pelo pedido chega no próximo check-in; dois pedidos seguidos não viram uma rajada.
const MinWakeGap = 30 * time.Second

func (a *Agent) wakeChan() chan struct{} {
	a.wakeOnce.Do(func() { a.wake = make(chan struct{}, 1) })
	return a.wake
}

// Wake pede o próximo check-in agora (Aula 17.3). Não bloqueia; pode ser chamado de
// qualquer goroutine, antes ou durante o Run. Se um check-in estiver em andamento, o
// seguinte vem logo depois dele (respeitando o MinWakeGap).
func (a *Agent) Wake() { a.wakeFor(ReasonSelfService) }

// WakeNeighbors adianta o check-in: o vigia da rede viu alguém ligar (docs/vizinhos.md).
func (a *Agent) WakeNeighbors() { a.wakeFor(ReasonNeighbors) }

// wakeFor é o Wake com o motivo.
func (a *Agent) wakeFor(reason string) {
	a.wakeReason.Store(reason)
	select {
	case a.wakeChan() <- struct{}{}:
	default:
	}
}

// waitTurn espera d, ou menos se o Wake for chamado. woke diz se foi antecipado.
func (a *Agent) waitTurn(ctx context.Context, d time.Duration) (woke bool, err error) {
	wctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var w atomic.Bool
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-a.wakeChan():
			w.Store(true)
			cancel()
		case <-done:
		}
	}()
	_ = a.sleep(wctx, d)
	if ctx.Err() != nil {
		return false, ctx.Err()
	}
	return w.Load(), nil
}

// Run executa o laço até o contexto acabar. Encerramento pedido não é erro.
func (a *Agent) Run(ctx context.Context) error {
	a.defaults()
	wait := initialDelay(a.rand, a.every(), a.restoreState())
	a.expect(wait + aliveSlack)
	if a.Alive != nil {
		safego.Loop(ctx, a.Logger, "sinal de vida", a.aliveLoop)
	}
	a.Logger.Info("laço de check-in iniciado", "first_checkin_in", wait.Round(time.Second).String(),
		"interval", a.every().String(), "scan_every", a.ScanEvery.String())

	if a.Watch != nil {
		safego.Loop(ctx, a.Logger, "vigia do estado", a.watchLoop)
	}
	if a.ProgramOpen != nil || a.InCall != nil {
		safego.Loop(ctx, a.Logger, "jobs adiados", a.blockedLoop)
	}
	safego.Loop(ctx, a.Logger, "canal em tempo real", a.channelLoop) // espera até o check-in dizer que o servidor tem o canal
	failures := 0
	var last time.Time
	for {
		a.expect(wait + aliveSlack)
		woke, err := a.waitTurn(ctx, wait)
		if err != nil {
			return nil
		}
		if woke {
			if gap := MinWakeGap - a.now().Sub(last); !last.IsZero() && gap > 0 {
				if err := a.sleep(ctx, gap); err != nil {
					return nil
				}
			}
			reason, _ := a.wakeReason.Load().(string)
			a.Logger.Info("check-in antecipado", "motivo", reason)
		} else {
			a.wakeReason.Store("")
		}
		a.expect(longCheckin)
		out := a.CheckIn(ctx)
		last = a.now()
		if ctx.Err() != nil {
			return nil
		}
		if out == outcomeTransient {
			a.Route.Invalidate() // o próximo ciclo testa de novo o caminho (direto ou relé)
			failures++
			wait = backoff(a.rand, failures, a.every())
		} else {
			failures = 0
			wait = nextCheckin(a.rand, a.every())
		}
		a.Logger.Debug("próximo check-in agendado", "in", wait.Round(time.Second).String(), "consecutive_failures", failures)
	}
}

// every é o intervalo de check-in que vale: o do servidor, se ele mandou, ou o do agente.
func (a *Agent) every() time.Duration {
	if m := a.serverEvery.Load(); m > 0 {
		return time.Duration(m) * time.Minute
	}
	return a.Interval
}

// stateWait: quanto o check-in espera a coleta do estado. O normal são segundos; a da segurança do dispositivo, de tempos em tempos, leva mais.
var stateWait = 5 * time.Minute

// hostState coleta o estado com prazo. Uma leitura que não volta (um disco de rede que sumiu, um canal sem ninguém do outro lado) prendia o
// agente: sem check-in, sem jobs e sem se atualizar, como se o computador estivesse desligado. nil: o check-in vai sem o estado, e o servidor
// fica com o último.
func (a *Agent) hostState(ctx context.Context) *protocol.MachineState {
	if a.stuckState != nil {
		select {
		case <-a.stuckState: // voltou, já velha: agora vale uma nova
			a.stuckState = nil
		default:
			a.Logger.Error("a coleta do estado continua presa: check-in sem ela")
			return nil
		}
	}
	done, collect := make(chan *protocol.MachineState, 1), a.State
	go func() {
		var s *protocol.MachineState
		if err := safego.Try(func() error { v := collect(ctx); s = &v; return nil }); err != nil {
			a.Logger.Error("a coleta do estado falhou: check-in sem ela", "error", err)
		}
		done <- s
	}()
	t := time.NewTimer(stateWait)
	defer t.Stop()
	select {
	case s := <-done:
		return s
	case <-ctx.Done():
	case <-t.C:
		a.Logger.Error("a coleta do estado não terminou a tempo: check-in sem ela", "espera", stateWait)
	}
	a.stuckState = done
	return nil
}

// restoreState aplica, na partida, o que ficou do último check-in: o intervalo mandado pelo
// servidor vale já (antes do primeiro check-in) e o relé também, mesmo reiniciando fora da rede.
// fresh: o agente acabou de ser instalado e nunca fez uma busca de atualizações.
func (a *Agent) restoreState() (fresh bool) {
	st, err := loadState(a.DataDir)
	if err != nil {
		return false
	}
	a.watchReboot(st.PendingReboot)
	if protocol.ValidCheckinMinutes(st.ServerCheckinMinutes) {
		a.serverEvery.Store(int64(st.ServerCheckinMinutes))
	}
	if a.Route != nil {
		a.Route.SetRelay(st.Relay)
	}
	a.setChannel(st.Channel)
	return st.NextScanAt.IsZero()
}

// applyServerInterval adota o intervalo mandado no check-in (0 ou fora dos limites: volta ao
// do agente). Devolve true se mudou (o estado precisa ser gravado).
func (a *Agent) applyServerInterval(minutes int, state *State) bool {
	if !protocol.ValidCheckinMinutes(minutes) {
		if minutes != 0 {
			a.Logger.Warn("intervalo de check-in do servidor fora dos limites; vale o do agente", "minutos", minutes)
		}
		minutes = 0
	}
	if int64(minutes) == a.serverEvery.Load() && state.ServerCheckinMinutes == minutes {
		return false
	}
	before := a.every()
	a.serverEvery.Store(int64(minutes))
	state.ServerCheckinMinutes = minutes
	if a.every() != before {
		origem := "servidor"
		if minutes == 0 {
			origem = "agente"
		}
		a.Logger.Info("intervalo de check-in mudou", "de", before.String(), "para", a.every().String(), "origem", origem)
	}
	return true
}

// CheckIn executa um ciclo completo e devolve o resultado.
func (a *Agent) CheckIn(ctx context.Context) outcome {
	a.defaults()
	start := a.now()

	// docs/rele.md: direto, ou pelo relé quando o servidor não responde (fora da rede). Na
	// mudança de rede, testa de novo na hora.
	if reason, _ := a.wakeReason.Load().(string); reason == ReasonNetwork {
		a.Route.Invalidate()
	}
	a.Route.Choose(ctx, a.baseURL())

	// 1. Uma busca que ficou para trás vai primeiro: ela levou minutos para ser feita.
	pending, err := loadPendingScan(a.DataDir)
	if err != nil {
		a.Logger.Warn("busca pendente ilegível", "error", err)
	}
	if pending != nil {
		if out := a.sendScan(ctx, *pending, "busca pendente"); out != outcomeOK {
			return out
		}
	}

	// Resultados de jobs que ficaram para trás, depois da busca pendente: o servidor confere
	// o rescan pela busca recebida, então ela tem de chegar antes do resultado.
	state, err := loadState(a.DataDir)
	if err != nil {
		a.Logger.Warn("estado do agente ilegível; recomeçando a agenda", "error", err)
	}
	if len(state.PendingJobResults) > 0 && !state.InventoryFirst {
		out := a.flushJobResults(ctx, &state)
		a.saveStateOrLog(state)
		if out != outcomeOK {
			return out
		}
	}

	// Reinício agendado por job (Aula 8.6): se a máquina já voltou, a busca deste ciclo
	// confirma o efeito e o resultado vai depois dela.
	rebooted := a.resolveReboot(ctx, &state)
	if state.PendingReboot == nil && rebooted != 0 {
		a.saveStateOrLog(state)
	}

	// 2. Check-in com o hash do inventário; o inventário só vai se o servidor não o tiver.
	inv, err := a.Inventory(ctx)
	if err != nil {
		a.Logger.Error("falha na coleta do inventário; check-in sem inventário", "error", err)
		inv = protocol.InventoryReport{}
	}
	// Rede e discos (Aula 12.1) vão no próprio check-in: são poucos bytes, e o servidor
	// guarda só o último. nil: o agente não coleta (testes, SO sem coletor).
	var host *protocol.MachineState
	if a.State != nil {
		if host = a.hostState(ctx); host != nil && len(host.Errors) > 0 {
			a.Logger.Warn("coleta de rede e discos incompleta", "errors", host.Errors)
		}
	}
	perf := a.perfBatch()
	reason, _ := a.wakeReason.Load().(string)
	unblocked := a.takeUnblocked()
	resp, err := a.Client.CheckInFull(ctx, inv.Hash, host, perf, reason, unblocked)
	if out := a.classify(err, "check-in"); out != outcomeOK {
		return out
	}
	a.wakeReason.Store("")
	a.unblockedSent(unblocked)
	a.setChannel(resp.Channel)
	if state.Channel != resp.Channel {
		state.Channel = resp.Channel
		a.saveStateOrLog(state)
	}
	if resp.Relay != nil && a.Route.SetRelay(resp.Relay.Addr) {
		state.Relay = a.Route.Relay()
		a.saveStateOrLog(state)
		a.Logger.Info("relé para fora da rede", "rele", state.Relay)
	}
	a.perfSent(len(perf), resp.Monitor)
	a.setTalk(resp.Talk)
	if a.CheckedIn != nil {
		a.CheckedIn(resp.NoRecovery)
	}
	if a.applyServerInterval(resp.CheckinMinutes, &state) {
		a.saveStateOrLog(state)
	}
	a.checkClock(resp.ServerTime)
	inventorySent := false
	if !resp.InventoryKnown && inv.Hash != "" {
		r, err := a.Client.SendInventory(ctx, inv)
		if out := a.classify(err, "envio do inventário"); out != outcomeOK {
			return out
		}
		inventorySent = true
		a.Logger.Info("inventário enviado", "status", r.Status, "hash", r.Hash, "software", len(inv.Software))
		if a.Client.SupportsStandardization() {
			a.Wake()
		}
	}
	if state.InventoryFirst && (inventorySent || resp.InventoryKnown) {
		state.InventoryFirst = false // o inventário de depois da instalação já está no servidor
		a.saveStateOrLog(state)
	}

	// 3. Catálogo offline anunciado pelo servidor (só o agente do Windows o usa). Uma falha
	// não interrompe o ciclo: a busca segue com o catálogo anterior, e o download continua
	// de onde parou no próximo check-in.
	if a.BaitPolicy != nil {
		a.BaitPolicy(resp.Bait)
	}
	if a.PenDrivePolicy != nil {
		a.PenDrivePolicy(resp.PenDrives)
	}
	if a.MicrosoftFallback != nil {
		a.MicrosoftFallback(resp.WinUpdateMicrosoft)
	}
	if resp.OfflineCatalog != nil && a.OfflineCatalog != nil {
		fresh := a.OfflineCatalog(ctx, *resp.OfflineCatalog)
		if ctx.Err() != nil {
			return outcomeTransient
		}
		if fresh && a.now().Before(state.NextScanAt) {
			a.Logger.Info("catálogo offline novo: a busca de atualizações sai neste ciclo", "busca_prevista", state.NextScanAt)
			state.NextScanAt = a.now().UTC()
		}
	}

	// O cache de repositórios vem antes da busca: o apt e o dnf da busca já passam por ele.
	if a.RepoCache != nil {
		a.RepoCache(ctx, resp.RepoCache)
		if ctx.Err() != nil {
			return outcomeTransient
		}
	}

	// Jobs (Aula 8.1): conferidos e aceitos antes da busca, que um rescan antecipa. O
	// estado é gravado já aqui: um job aceito não roda de novo nem se o agente cair agora.
	accepted := a.acceptJobs(resp.Jobs, &state)
	// Ligar pela rede (Aula 22.2): primeiro, porque é rápido e a máquina a acordar está
	// esperando a janela; o resultado vai com os outros no fim do ciclo.
	if len(accepted.wakes) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runWakeOnLAN(ctx, accepted.wakes)...)
		a.saveStateOrLog(state)
	}
	// Vizinhos (docs/vizinhos.md): a varredura da rede; o resultado vai no estado do próximo
	// check-in, que vem logo.
	if len(accepted.neighbors) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runNeighbors(ctx, accepted.neighbors)...)
		a.saveStateOrLog(state)
		a.wakeFor(ReasonNeighbors)
	}
	// Tela remota: logo, porque o admin está olhando a página esperando.
	if len(accepted.screens) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runScreens(ctx, accepted.screens)...)
		a.saveStateOrLog(state)
	}
	if len(resp.Jobs) > 0 {
		a.saveStateOrLog(state)
	}
	// Perguntas ao parque: a resposta vai já, sem esperar a busca e as instalações.
	if len(accepted.queries) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runQueries(ctx, accepted.queries)...)
		a.saveStateOrLog(state)
		if !state.InventoryFirst {
			out := a.flushJobResults(ctx, &state)
			a.saveStateOrLog(state)
			if out != outcomeOK {
				return out
			}
		}
	}

	// Correções rápidas e diagnóstico do atendimento: como as perguntas, na hora (quem atende
	// espera na tela). A correção vem antes: o diagnóstico pedido junto já mostra o efeito.
	if len(accepted.quickFixes) > 0 || len(accepted.diagnoses) > 0 || len(accepted.messages) > 0 || len(accepted.isolations) > 0 || len(accepted.localAdmins) > 0 || len(accepted.localAdminsOn) > 0 || len(accepted.tempAdmins) > 0 ||
		len(accepted.fileVaults) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runMessages(ctx, accepted.messages)...)
		state.PendingJobResults = append(state.PendingJobResults, a.runIsolations(ctx, accepted.isolations)...)
		state.PendingJobResults = append(state.PendingJobResults, a.runLocalAdminOn(ctx, accepted.localAdminsOn)...) // antes da troca, que desliga
		state.PendingJobResults = append(state.PendingJobResults, a.runLocalAdmin(ctx, accepted.localAdmins)...)
		state.PendingJobResults = append(state.PendingJobResults, a.runTempAdmins(ctx, accepted.tempAdmins)...)
		state.PendingJobResults = append(state.PendingJobResults, a.runFileVaults(ctx, accepted.fileVaults)...) // depois da senha da conta de suporte
		state.PendingJobResults = append(state.PendingJobResults, a.runQuickFixes(ctx, accepted.quickFixes)...)
		if len(accepted.diagnoses) > 0 {
			state.PendingJobResults = append(state.PendingJobResults, a.runDiagnoses(ctx, accepted.diagnoses)...)
		}
		a.saveStateOrLog(state)
		if !state.InventoryFirst {
			out := a.flushJobResults(ctx, &state)
			a.saveStateOrLog(state)
			if out != outcomeOK {
				return out
			}
		}
	}

	// Terminal do administrador: como as perguntas, na hora (o admin espera a saída na tela).
	// O pedido de permissão (Telegram) vem antes: o comando que chegou junto já a encontra.
	if len(accepted.asks) > 0 || len(accepted.commands) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runTerminalAsks(ctx, accepted.asks)...)
		state.PendingJobResults = append(state.PendingJobResults, a.runCommands(ctx, accepted.commands)...)
		a.saveStateOrLog(state)
		if !state.InventoryFirst {
			out := a.flushJobResults(ctx, &state)
			a.saveStateOrLog(state)
			if out != outcomeOK {
				return out
			}
		}
	}
	// Instalações (Aula 8.4) antes da busca: a busca seguinte mostra o efeito. O job já foi
	// gravado como visto: se o agente cair no meio, ele não roda de novo (no máximo uma vez).
	updateResults := a.runUpdates(ctx, accepted.updates)
	// Atualizações do Windows (Aula 16.1): mesma regra; o resultado vai depois da busca.
	updateResults = append(updateResults, a.runWinUpdates(ctx, accepted.winUpdates)...)
	// Atualizações da Apple (docs/macos.md): o Mac aceita a encomenda e cuida dela em segundo plano.
	updateResults = append(updateResults, a.runMacUpdates(ctx, accepted.macUpdates)...)
	if ctx.Err() != nil {
		state.PendingJobResults = append(state.PendingJobResults, updateResults...)
		if rebooted != 0 {
			a.queueJobResult(&state, rebooted, protocol.JobResultOK, "máquina reiniciada; busca feita depois do boot")
		}
		a.saveStateOrLog(state)
		return outcomeTransient
	}

	// Programas de terceiros (Aula 14.4): depois das instalações do sistema; o inventário
	// de depois vai antes dos resultados, que o servidor confere por ele.
	if len(accepted.thirdParty) > 0 {
		res, ran := a.runThirdParty(ctx, accepted.thirdParty)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		// Nenhum instalador rodou (download falhou, recusa): o inventário não mudou.
		if ran {
			a.resendInventory(ctx, &state)
			if a.Client.SupportsStandardization() {
				a.Wake()
			}
		}
		a.saveStateOrLog(state)
	}

	// Programa novo no Linux (docs/linux.md): o inventário de depois vai antes dos resultados.
	if len(accepted.adds) > 0 {
		res, ran := a.runAdds(ctx, accepted.adds)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		if ran {
			a.resendInventory(ctx, &state)
			a.Wake() // o programa pode ser o que faltava ao próprio agente (LateCapability): o painel fica sabendo já
		}
		a.saveStateOrLog(state)
	}

	// Remoção de programas: depois das instalações; o inventário de depois vai antes dos
	// resultados (a página do programa e a campanha conferem por ele).
	if len(accepted.uninstalls) > 0 {
		res, ran := a.runUninstalls(ctx, accepted.uninstalls)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		if ran {
			a.resendInventory(ctx, &state)
		}
		a.saveStateOrLog(state)
	}

	// Bundles de script (Aula 23.8): depois das instalações. Um script pode ter instalado ou
	// removido programa, então o inventário de depois vai antes dos resultados.
	if len(accepted.scripts) > 0 {
		res, ran := a.runScripts(ctx, accepted.scripts)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		if ran {
			a.resendInventory(ctx, &state)
			if a.Client.SupportsStandardization() {
				a.Wake()
			}
		}
		a.saveStateOrLog(state)
	}

	// Atalhos na área de trabalho de todos os usuários (protocol.DesktopShortcut): depois das
	// instalações e dos scripts, para o programa instalado agora já ganhar o atalho.
	if resp.DesktopShortcuts != nil && a.DesktopShortcuts != nil {
		a.DesktopShortcuts(ctx, *resp.DesktopShortcuts)
	}
	if a.NeighborsOn != nil {
		a.NeighborsOn(ctx, resp)
	}

	// Limpeza de temporários: depois das instalações (os instaladores dos jobs já saíram).
	if len(accepted.cleanups) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runCleanups(ctx, accepted.cleanups)...)
		a.saveStateOrLog(state)
		if ctx.Err() != nil {
			return outcomeTransient
		}
	}

	// Senha da BIOS (Aula 21.5): depois das instalações; o inventário de depois (o firmware
	// com a senha definida) vai antes do resultado, que o servidor confere por ele.
	if len(accepted.bios) > 0 {
		res, ran := a.runBIOS(ctx, accepted.bios)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		if ran {
			a.resendInventory(ctx, &state)
		}
		a.saveStateOrLog(state)
	}

	// Configurações da BIOS (docs/bios-config.md): depois da senha; o inventário de depois
	// (as configurações com os valores novos) vai antes do resultado, que o servidor confere.
	if len(accepted.biosSettings) > 0 {
		res, ran := a.runBIOSSettings(ctx, accepted.biosSettings)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		if ran {
			a.resendInventory(ctx, &state)
		}
		a.saveStateOrLog(state)
	}

	// Ordem de inicialização (docs/bios-inicializacao.md): o inventário de depois vai antes do resultado, como nas configurações.
	if len(accepted.biosBoot) > 0 {
		res, ran := a.runBIOSBoot(ctx, accepted.biosBoot)
		state.PendingJobResults = append(state.PendingJobResults, res...)
		if ctx.Err() != nil {
			state.InventoryFirst = state.InventoryFirst || ran
			a.saveStateOrLog(state)
			return outcomeTransient
		}
		if ran {
			a.resendInventory(ctx, &state)
		}
		a.saveStateOrLog(state)
	}

	// Reinício pedido: agendado depois das instalações (o aviso corre enquanto a busca e
	// os envios terminam). O estado é gravado já: se o agente cair, ele sabe que esperar.
	if len(accepted.reboots) > 0 {
		a.scheduleReboots(ctx, &state, accepted.reboots)
		a.saveStateOrLog(state)
	}

	// 4. Busca de atualizações, quando devida ou pedida por um job.
	scanSent := false
	byJob := accepted.forceScan() || rebooted != 0
	if !a.now().Before(state.NextScanAt) || byJob || a.rebootSettled(ctx, state) {
		a.Logger.Info("busca de atualizações iniciada", "por_job", byJob)
		rep := a.Scan(ctx)
		if ctx.Err() != nil {
			return outcomeTransient
		}
		state.LastScanAt = rep.ScannedAt
		if state.LastScanAt.IsZero() {
			state.LastScanAt = a.now().UTC()
		}
		state.NextScanAt = nextScanAt(a.rand, state.LastScanAt, a.ScanEvery).UTC()
		state.RebootPending = rep.Reboot != nil && rep.Reboot.Pending != nil && *rep.Reboot.Pending
		if err := saveState(a.DataDir, state); err != nil {
			a.Logger.Error("não foi possível gravar a agenda; a busca pode se repetir no próximo reinício", "error", err)
		}
		if err := savePendingScan(a.DataDir, rep); err != nil {
			a.Logger.Error("não foi possível guardar a busca no disco", "error", err)
		}
		// O resultado do rescan fica guardado junto com a busca: se o envio falhar agora,
		// os dois vão no próximo ciclo, a busca primeiro.
		for _, id := range accepted.rescans {
			a.queueJobResult(&state, id, protocol.JobResultOK, "inventário e busca de atualizações enviados")
		}
		state.PendingJobResults = append(state.PendingJobResults, updateResults...)
		if rebooted != 0 {
			a.queueJobResult(&state, rebooted, protocol.JobResultOK, "máquina reiniciada; busca feita depois do boot")
		}
		a.saveStateOrLog(state)
		a.Logger.Info("busca de atualizações concluída", "sources", len(rep.Scans),
			"duration", a.now().Sub(start).Round(time.Second).String(), "next_scan_at", state.NextScanAt)
		if out := a.sendScan(ctx, rep, "busca"); out != outcomeOK {
			return out
		}
		scanSent = true
	}

	// Troca de endereço (Aula 9.2), com o ciclo já entregue pelo endereço atual: o
	// resultado vai pelo endereço novo e, se chegar, o agente passa a usá-lo. Uma falha
	// vira resultado "falhou", entregue logo abaixo pelo endereço atual.
	if state.PendingServerMove != nil {
		a.moveServer(ctx, &state)
		a.saveStateOrLog(state)
		if ctx.Err() != nil {
			return outcomeTransient
		}
	}

	// Desligar (Aula 22.3): por último, depois de tudo do ciclo; o resultado sai logo abaixo,
	// antes do prazo do desligar.
	if len(accepted.shutdowns) > 0 {
		state.PendingJobResults = append(state.PendingJobResults, a.runShutdowns(ctx, accepted.shutdowns)...)
		a.saveStateOrLog(state)
		if ctx.Err() != nil {
			return outcomeTransient
		}
	}

	// Resultados dos jobs deste ciclo (e as recusas), depois da busca.
	if len(state.PendingJobResults) > 0 && !state.InventoryFirst {
		out := a.flushJobResults(ctx, &state)
		a.saveStateOrLog(state)
		if out != outcomeOK {
			return out
		}
	}

	a.Logger.Info("check-in concluído", "inventory_sent", inventorySent, "scan_sent", scanSent,
		"duration", a.now().Sub(start).Round(time.Millisecond).String())

	// 5. Atualização do agente, por último: os relatórios deste ciclo já foram entregues.
	if resp.AgentUpdate != nil && a.Update != nil {
		a.Update(ctx, resp.AgentUpdate.Version)
	}
	return outcomeOK
}

func (a *Agent) saveStateOrLog(s State) {
	if err := saveState(a.DataDir, s); err != nil {
		a.Logger.Error("não foi possível gravar o estado do agente", "error", err)
	}
}

// sendScan envia uma busca e remove a pendência quando o servidor a aceita ou recusa
// (recusada, ela não vai passar nunca: guardá-la travaria todos os ciclos seguintes).
func (a *Agent) sendScan(ctx context.Context, rep protocol.PatchScanReport, what string) outcome {
	_, err := a.Client.SendScan(ctx, rep)
	out := a.classify(err, "envio da "+what)
	if out == outcomeOK || out == outcomeRejected {
		if err := removePendingScan(a.DataDir); err != nil {
			a.Logger.Warn("não foi possível remover a busca pendente", "error", err)
		}
	}
	if out == outcomeOK {
		a.Logger.Info(what+" enviada", "scanned_at", rep.ScannedAt)
	}
	return out
}

// classify registra a falha no nível certo e a converte em resultado do ciclo.
func (a *Agent) classify(err error, what string) outcome {
	var rejected *RejectedError
	var transient *TransientError
	switch {
	case err == nil:
		return outcomeOK
	case errors.Is(err, ErrUnauthorized):
		a.Logger.Error(what+": credencial recusada; registre a máquina de novo (patchd-agent enroll)", "error", err)
		return outcomeUnauthorized
	case errors.As(err, &rejected):
		a.Logger.Error(what+": conteúdo recusado pelo servidor", "error", err)
		return outcomeRejected
	case errors.As(err, &transient):
		a.Logger.Warn(what+": servidor indisponível; nova tentativa com espera crescente", "error", err)
		return outcomeTransient
	default:
		a.Logger.Warn(what+" interrompido", "error", err)
		return outcomeTransient
	}
}

// checkClock avisa quando o relógio desta máquina diverge do servidor.
func (a *Agent) checkClock(server time.Time) {
	if server.IsZero() {
		return
	}
	if skew := a.now().Sub(server); skew > maxClockSkew || skew < -maxClockSkew {
		a.Logger.Warn("relógio desta máquina divergente do servidor", "skew_seconds", int64(skew.Seconds()))
	}
}

// baseURL: o endereço do servidor (o job server_url troca, de outra goroutine).
func (a *Agent) baseURL() string {
	a.clientMu.RLock()
	defer a.clientMu.RUnlock()
	return a.Client.BaseURL
}
