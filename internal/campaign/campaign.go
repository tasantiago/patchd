// Package campaign leva um mesmo pedido pelo parque, uma etapa por vez. A campanha é por
// localização (scope.go): as etapas são o piloto opcional (um prédio ou um andar) e depois os
// demais alvos, gravados na criação, cada máquina na janela do seu prédio. A etapa
// seguinte só recebe jobs quando todos os da atual terminaram com sucesso e o tempo de
// observação passou; qualquer job sem sucesso pausa a campanha: quem decide seguir é o admin.
package campaign

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/window"
)

// Estados.
const (
	StateRunning  = "em_andamento"
	StatePaused   = "pausada"
	StateDone     = "concluida"
	StateCanceled = "cancelada"
)

// Limites.
const (
	MaxObserve = 30 * 24 * time.Hour
	MaxSources = 50
)

// Campanhas de "tudo" (pedido de 04/11/2026): não são um tipo de job, e cada máquina recebe o que
// falta para ela, no próximo check-in (ou na janela do prédio).
const (
	// TypeOSAll: todas as atualizações do sistema pendentes e aprovadas em Patch. Linux: um
	// update com os pacotes; Windows: um windows_update com os KBs (o que a fonte da política
	// mostra); macOS: um macos_update, a encomenda que o Mac leva em segundo plano (docs/macos.md).
	TypeOSAll = "sistema_todas"
	// TypeThirdPartyAll: todos os programas de terceiros aprovados, cada um na versão aprovada
	// mais nova e só onde já está instalado em versão antiga (um job por programa).
	TypeThirdPartyAll = "terceiros_todos"
)

// AppVersion é um programa e a versão aprovada que a campanha leva.
type AppVersion struct{ App, Version string }

// slot: o programa como ele vai no job. A versão aprovada só para os Macs leva o sistema no nome ("google-chrome/macos").
func (a AppVersion) slot() string {
	app, _, _ := strings.Cut(a.App, "/")
	return app
}

// Por que o ThirdPartyPlanner deixa uma máquina fora: os motivos que a campanha de todos os programas trata à parte.
const (
	SkipNoProgram   = "sem o programa"
	SkipNoInventory = "sem inventário do Windows ou do macOS"
	SkipNoArch      = "arquitetura desconhecida"
	SkipNoMacRule   = "sem regra do Installomator para o macOS"
)

// ThirdPartyCatalog lista os programas aprovados (a versão aprovada mais nova de cada um; a só dos Macs, à parte), para
// a campanha TypeThirdPartyAll. O ThirdPartyPlanner que também for um catálogo serve a ela.
type ThirdPartyCatalog interface {
	Approved(ctx context.Context) ([]AppVersion, error)
}

// isAll: a campanha é de "tudo".
func isAll(t string) bool { return t == TypeOSAll || t == TypeThirdPartyAll }

// Campaign é uma campanha. CurrentIdx é a posição da etapa atual em Scope.Stages; LaunchedIdx,
// a da última etapa cujos jobs já foram criados (-1: nenhuma); AcceptedIdx, a da etapa cujas
// falhas o admin aceitou ao retomar (-1: nenhuma).
type Campaign struct {
	quietSpent bool // só durante a nova tentativa: esta máquina já esperou reunião o bastante
	// Provider selects an orchestration mechanism. Empty means the historical agent.
	Provider     string
	ProviderSpec json.RawMessage
	ID           int64
	Name         string
	Type         string
	Sources      []string // update: as fontes (pacotes fonte); windows_update (Aula 16.4): os KBs ("KB5127648")
	App          string   // thirdparty (Aula 14.7) e instalar: a regra do programa (libreoffice)
	Version      string   // thirdparty: a versão aprovada que a campanha leva a todas as etapas
	// Remove (desinstalar): o programa que a campanha tira das máquinas, onde ele está instalado
	// para a máquina toda e tem desinstalação silenciosa.
	Remove      *RemoveTarget
	RebootDelay time.Duration // reboot (Aula 16.5): o aviso aos usuários antes do reinício
	// Scope: a campanha por localização (prédios, andares e piloto), com as etapas. nil: a
	// campanha antiga, pelos grupos de implantação removidos (só histórico), ou a de outro
	// provedor (Apple Business).
	Scope     *Scope
	UseWindow bool
	// Daily: horário fixo todo dia (ex.: 02:00 por 3 h, no fuso do painel), para todos os
	// prédios, sem depender da janela de cada um. Nil: com prazo, ou na janela do prédio.
	Daily *window.Window
	// MicrosoftFallback: windows_update e todas do sistema; se a fonte da política falhar ou
	// não oferecer o KB, o job vai com a fonte Microsoft (precisa da reserva ligada em
	// Parâmetros e de um agente que a entenda).
	MicrosoftFallback bool
	// CloseDelay (terceiros, só com horário fixo ou janela): com o programa aberto, o agente
	// avisa quem estiver na sessão, espera isso e fecha o programa (normal, e à força se ele
	// não fechar). 0: não fecha, adia como sempre. Só para agentes que anunciam a capacidade.
	CloseDelay time.Duration
	// AutoResend: quantas vezes, por máquina, o motor reenvia sozinho o job que falhou ou
	// expirou (máquina desligada, rede) antes de contar como falha e pausar; 0: nenhuma. O
	// recusado não volta sozinho (assinatura, sistema: tende a recusar de novo).
	AutoResend int
	// Wake (docs/wake-on-lan.md, Aula 22.3): no início da janela (ou do horário fixo), ligar
	// pela rede as máquinas da etapa desligadas com job da campanha; quando os jobs delas
	// terminam, desligar só as que o patchd ligou e sem ninguém conectado. Só com janela ou
	// horário fixo.
	Wake        bool
	Observe     time.Duration
	TTL         time.Duration // prazo dos jobs sem janela
	State       string
	CurrentIdx  int
	LaunchedIdx int
	AcceptedIdx int
	RingDoneAt  *time.Time
	Detail      string
	Notes       []string // um resumo por etapa liberada: jobs criados e quem ficou fora (Aula 14.7)
	CreatedBy   string
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// ArchivedAt: arquivada (só a encerrada): fora da lista, sem perder nada. nil: na lista.
	ArchivedAt *time.Time
	// OriginID: a primeira execução do conjunto, quando esta veio de outra (repeat.go). 0: não veio.
	OriginID int64
}

// Finished: concluída ou cancelada (o motor não mexe mais nela).
func (c Campaign) Finished() bool { return c.State == StateDone || c.State == StateCanceled }

// stage: o nome da etapa atual nas notas e no detalhe.
func (c Campaign) stage() string { return c.StageLabel(c.CurrentIdx) }

// Target diz o que a campanha leva: as fontes do update, ou o programa e a versão.
func (c Campaign) Target() string {
	if c.Provider == "apple_business" {
		return "macOS via Apple Business / Blueprint"
	}
	switch c.Type {
	case TypeOSAll:
		return "todas as atualizações do sistema aprovadas em Patch"
	case TypeThirdPartyAll:
		return "todos os programas de terceiros aprovados, onde já estão instalados"
	}
	if c.Type == jobs.TypeThirdParty {
		return c.App + " " + c.Version
	}
	if c.Type == jobs.TypeReboot {
		return fmt.Sprintf("onde houver reinício pendente, com aviso de %d min", int(c.RebootDelay/time.Minute))
	}
	if c.Type == jobs.TypeUninstall && c.Remove != nil {
		return "remover " + c.Remove.Label()
	}
	if c.Type == jobs.TypeInstall {
		return c.App + " nos computadores com Linux"
	}
	return strings.Join(c.Sources, ", ")
}

// Validate confere uma campanha nova.
func (c Campaign) Validate() error {
	switch {
	case strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 100: // em caracteres, como o maxlength do formulário
		return errors.New("dê um nome à campanha (até 100 caracteres)")
	case !jobs.KnownType(c.Type) && !isAll(c.Type):
		return fmt.Errorf("tipo de job desconhecido %q", c.Type)
	case c.Type == jobs.TypeReboot && (c.RebootDelay < jobs.MinRebootDelay || c.RebootDelay > jobs.MaxRebootDelay):
		return fmt.Errorf("o aviso do reinício fica entre %v e %v", jobs.MinRebootDelay, jobs.MaxRebootDelay)
	case c.Type != jobs.TypeReboot && c.RebootDelay != 0:
		return errors.New("só a campanha de reinício leva aviso")
	case c.Wake && !c.UseWindow && c.Daily == nil:
		return errors.New("ligar pela rede vai com a janela do prédio ou o horário fixo (de madrugada), não com o prazo")
	case c.AutoResend < 0 || c.AutoResend > MaxAutoResend:
		return fmt.Errorf("os reenvios automáticos vão de 0 a %d", MaxAutoResend)
	case c.Type == jobs.TypeMacUpdate:
		return errors.New("a atualização do macOS vai na campanha de todas as atualizações do sistema")
	case c.Type == jobs.TypeServerURL:
		return errors.New("campanha de troca de endereço ainda não existe: use o painel (Jobs) ou job create -type server_url -machine")
	case c.Type == jobs.TypeBIOSPassword:
		return errors.New("a senha da BIOS é gravada máquina a máquina, pelo painel (aba Hardware)")
	case c.Type == jobs.TypeUpdate && (len(c.Sources) == 0 || len(c.Sources) > MaxSources):
		return fmt.Errorf("a campanha de update leva de 1 a %d fontes", MaxSources)
	case c.Type == jobs.TypeWinUpdate && (len(c.Sources) == 0 || len(c.Sources) > jobs.MaxWinUpdates):
		return fmt.Errorf("a campanha do Windows leva de 1 a %d KBs", jobs.MaxWinUpdates)
	case c.Type != jobs.TypeUpdate && c.Type != jobs.TypeWinUpdate && len(c.Sources) > 0:
		return errors.New("só a campanha de update leva fontes, e a do Windows, KBs")
	case c.Type == jobs.TypeThirdParty && (c.App == "" || c.Version == "" || len(c.App) > 64 || len(c.Version) > 64):
		return errors.New("a campanha de terceiros leva o programa e a versão aprovada (-app e -version)")
	case c.Type == jobs.TypeInstall && (c.App == "" || c.Version != "" || len(c.App) > 64):
		return errors.New("a campanha de instalar no Linux leva o programa da lista, sem versão")
	case c.Type != jobs.TypeThirdParty && c.Type != jobs.TypeInstall && (c.App != "" || c.Version != ""):
		return errors.New("só a campanha de terceiros leva programa e versão")
	case c.Type == jobs.TypeUninstall && c.Remove == nil:
		return errors.New("a campanha de remoção leva o programa a remover")
	case c.Type != jobs.TypeUninstall && c.Remove != nil:
		return errors.New("só a campanha de remoção leva programa a remover")
	case c.Scope == nil:
		return errors.New("escolha os prédios e andares da campanha")
	case c.Observe < 0 || c.Observe > MaxObserve:
		return fmt.Errorf("observação fora de 0 a %v", MaxObserve)
	case c.CloseDelay != 0 && c.Type != jobs.TypeThirdParty && c.Type != TypeThirdPartyAll:
		return errors.New("fechar o programa aberto só vale nas campanhas de terceiros")
	case c.CloseDelay != 0 && !c.UseWindow && c.Daily == nil:
		return errors.New("fechar o programa aberto precisa de horário: em horário fixo (de madrugada) ou na janela do prédio")
	case c.CloseDelay != 0 && (c.CloseDelay < jobs.MinCloseNotice*time.Minute || c.CloseDelay > jobs.MaxCloseNotice*time.Minute):
		return fmt.Errorf("o aviso antes de fechar o programa fica entre %d e %d minutos", jobs.MinCloseNotice, jobs.MaxCloseNotice)
	case c.MicrosoftFallback && c.Type != jobs.TypeWinUpdate && c.Type != TypeOSAll:
		return errors.New("a fonte reserva da Microsoft só vale nas campanhas do Windows")
	case c.UseWindow && c.Daily != nil:
		return errors.New("escolha um: na janela de cada prédio ou em horário fixo")
	case !c.UseWindow && c.Daily == nil && (c.TTL < jobs.MinTTL || c.TTL > jobs.MaxTTL):
		return fmt.Errorf("prazo dos jobs fora de %v a %v", jobs.MinTTL, jobs.MaxTTL)
	}
	if c.Daily != nil {
		if err := c.Daily.Validate(); err != nil {
			return fmt.Errorf("horário fixo: %w", err)
		}
	}
	if c.Remove != nil {
		if err := c.Remove.Validate(); err != nil {
			return err
		}
	}
	if c.Type == jobs.TypeWinUpdate {
		for _, kb := range c.Sources {
			if n, ok := jobs.NormalizeKB(kb); !ok || n != kb {
				return fmt.Errorf("KB %q fora do formato (KB5127648)", kb)
			}
		}
	}
	return c.Scope.validate()
}

// JobState é o que a campanha precisa saber de cada job dela.
type JobState struct {
	ID         int64
	MachineID  string
	State      string
	Detail     string
	FinishedAt *time.Time // quando encerrou (Aula 14.9: o adiado conta o intervalo daqui)
	// Unblocked: o agente avisou que o programa que adiou o job fechou; a nova tentativa sai
	// na hora, sem esperar o RetryAfter.
	Unblocked *time.Time
	// Slot: o que o job leva, quando uma máquina recebe mais de um na mesma campanha (na de
	// todos os programas de terceiros, o programa). Vazio: um job por máquina.
	Slot string
	// NotBefore: o início da janela (ou do horário fixo) do job; nil: sem janela.
	NotBefore *time.Time
}

// WakeRecord (Aula 22.3): o ligar e o desligar de uma máquina num grupo da campanha.
type WakeRecord struct {
	CampaignID  int64
	Idx         int
	MachineID   string
	RequestedAt time.Time
	// WakeRequestID: o pedido de ligar (0: não saiu; o motivo em Problem).
	WakeRequestID int64
	Problem       string
	// ShutdownJobID: o job de desligar (0: ainda não, ou não vai; o motivo em ShutdownNote).
	ShutdownJobID int64
	ShutdownNote  string
	// Lidos com o registro: a máquina respondeu ao pacote (o primeiro check-in depois dele) e
	// a situação do job de desligar.
	AnsweredAt                    *time.Time
	ShutdownState, ShutdownDetail string
}

// ShutdownDecided: o desligar já foi decidido (o job saiu, ou ficou anotado por que não).
func (w WakeRecord) ShutdownDecided() bool { return w.ShutdownJobID != 0 || w.ShutdownNote != "" }

// Store é o que a campanha usa do banco.
type Store interface {
	jobs.Queue
	ExpireJobs(ctx context.Context, now time.Time) (int64, error)
	RunningCampaigns(ctx context.Context) ([]Campaign, error)
	SaveCampaign(ctx context.Context, c Campaign, from string) (bool, error)
	CampaignJobs(ctx context.Context, id int64, idx int) ([]JobState, error)
	// CampaignTargets: os alvos gravados da campanha por localização na etapa idx (idx < 0: todas).
	CampaignTargets(ctx context.Context, id int64, idx int) ([]Target, error)
	DismissJob(ctx context.Context, id int64, why string) (bool, error)
	// TakeResend: o pedido de reenvio do admin (os motivos), esvaziado ao ler.
	TakeResend(ctx context.Context, id int64) ([]string, error)
	// Ligar e desligar na janela (Aula 22.3).
	SaveCampaignWake(ctx context.Context, w WakeRecord) error
	CampaignWakes(ctx context.Context, id int64, idx int) ([]WakeRecord, error)
	LastSeen(ctx context.Context, ids []string) (map[string]time.Time, error)
}

// Novas tentativas dos jobs adiados (Aula 14.9): o agente responde "adiado" quando não deu
// agora (programa aberto, outro instalador rodando). A campanha pede de novo depois de
// RetryAfter, até MaxAttempts jobs por máquina na etapa; esgotadas, conta como falha e pausa.
const (
	RetryAfter  = time.Hour
	MaxAttempts = 24
)

// Reenvio das falhas: os motivos (o estado do job, ou o adiado que esgotou as tentativas).
const (
	ReasonFailed    = jobs.StateFailed
	ReasonExpired   = jobs.StateExpired
	ReasonRejected  = jobs.StateRejected
	ReasonPostponed = "adiado no limite de tentativas"
	// MaxAutoResend: o maior AutoResend.
	MaxAutoResend = 5
)

// ResendReasons: os motivos que o admin pode reenviar, na ordem da tela.
var ResendReasons = []string{ReasonExpired, ReasonFailed, ReasonRejected, ReasonPostponed}

// ThirdPartyPlanner decide a campanha de terceiros (Aula 14.7). Ready confere, a cada etapa
// liberado, que a versão continua aprovada e que o instalador confere no cache: reason não
// vazio pausa a campanha com o motivo. Job decide a máquina: os parâmetros do job, ou por
// que ela fica fora (skip: "em dia", "duplicado", "sem o programa"...).
type ThirdPartyPlanner interface {
	Ready(ctx context.Context, app, version string) (reason string, err error)
	Job(ctx context.Context, machineID, app, version string) (p *jobs.ThirdPartyParams, skip string, err error)
}

// LinuxPlanner decide a campanha que instala um programa nos computadores com Linux (docs/linux.md). O ThirdPartyPlanner que também
// for um serve a ela.
type LinuxPlanner interface {
	LinuxReady(app string) (reason string)
	LinuxJob(ctx context.Context, machineID, app string) (p *jobs.InstallParams, skip string, err error)
}

// Engine avança as campanhas.
type Engine struct {
	Store Store
	Key   ed25519.PrivateKey
	// Pending devolve as pendências avaliadas da máquina (para o update); found false:
	// máquina fora da frota.
	Pending func(ctx context.Context, machineID string) ([]protocol.PendingItem, bool, error)
	// BuildingWindows devolve as janelas ativas por prédio (campanha por localização). nil: nenhuma.
	BuildingWindows func(ctx context.Context) (map[int64]window.Window, error)
	// Locate devolve onde o resolvedor põe cada máquina agora (campanha por localização): a
	// máquina que mudou de prédio, ou de andar numa etapa por andar, não recebe job. nil: sem
	// essa conferência. A máquina ausente do mapa (aposentada, excluída) cai no jobs.Issue.
	Locate func(ctx context.Context, ids []string) (map[string]Location, error)
	// Scan devolve a busca atual da máquina (Aula 16.4, campanha do Windows): o job leva os
	// UpdateIDs que ela mostra na fonte da política. nil: as máquinas ficam fora.
	Scan func(ctx context.Context, machineID string) (protocol.PatchScanReport, bool, error)
	// ThirdParty decide a campanha thirdparty; nil: elas pausam na primeira etapa.
	ThirdParty ThirdPartyPlanner
	// MicrosoftAllowed: a fonte reserva da Microsoft está ligada em Parâmetros. nil: desligada.
	MicrosoftAllowed func() bool
	// CanCloseApps: o agente da máquina anunciou que fecha o programa com aviso. nil: ninguém.
	CanCloseApps func(ctx context.Context, machineID string) (bool, error)
	// Quiet (docs/nao-atrapalhar.md): o administrador ligou o "não atrapalhar" e o agente da
	// máquina sabe esperar a reunião acabar. nil: ninguém espera.
	Quiet func(ctx context.Context, machineID string) (bool, error)
	// Wake liga a máquina pela rede (Aula 22.3, o pedido do internal/wakereq): o ID do pedido,
	// ou, sem ele, por que não saiu. nil: as campanhas com Wake não ligam ninguém.
	Wake func(ctx context.Context, machineID, by string) (requestID int64, problem string, err error)
	// CanShutdown: o agente da máquina anunciou o job desligar. nil: ninguém.
	CanShutdown func(ctx context.Context, machineID string) (bool, error)
	// Inventory devolve o inventário atual da máquina (a campanha de remoção acha nele a entrada
	// a remover). nil: as máquinas ficam fora.
	Inventory func(ctx context.Context, machineID string) (protocol.InventoryReport, bool, error)
	// CanUninstall: o agente da máquina anunciou o job desinstalar. nil: ninguém.
	CanUninstall func(ctx context.Context, machineID string) (bool, error)
	// WinCache: o job do Windows desta máquina vai pelo cache do servidor (docs/cache-windows.md).
	// nil: nenhuma.
	WinCache func(ctx context.Context, machineID string) (bool, error)
	// MacUpdates (docs/macos.md): o que vai no job do Mac: o que a lista da Apple dele mostra e as
	// aprovações deixam; skip: por que ele fica fora. nil: os Macs ficam fora.
	MacUpdates func(ctx context.Context, machineID string) (list []jobs.MacUpdate, skip string, err error)
	// MacAuthority: a conta que autoriza a atualização no Mac com Apple Silicon, para ele a fazer sozinho na janela. nil, ou
	// vazia: não há, e é a vez da pessoa.
	MacAuthority func(ctx context.Context, machineID string) (jobs.MacAuthority, error)
	// MacDeadline: até quando a pessoa pode escolher a hora. nil: sem prazo.
	MacDeadline func(now time.Time) time.Time
	Logger      *slog.Logger
	// Só no pedido fora de campanha (order.go): allow diz, com o job montado, se ele sai; issued recebe o que saiu.
	allow  func(typ string, params json.RawMessage) (skip string)
	issued func(jobs.Record)
}

// quiet põe o "não atrapalhar" no job, quando o administrador ligou e o agente sabe esperar.
func (e *Engine) quiet(ctx context.Context, c *Campaign, req *jobs.Request) error {
	if e.Quiet == nil || c.quietSpent || !jobs.CanQuiet(req.Type) {
		return nil
	}
	ok, err := e.Quiet(ctx, req.MachineID)
	if err != nil || !ok {
		return err
	}
	req.Params, err = jobs.WithQuiet(req.Type, req.Params)
	return err
}

// quietSpent: a máquina (e o programa) já esperou reunião jobs.MaxQuietAttempts vezes nesta
// etapa. Dali em diante o job vai sem o "não atrapalhar": a espera nunca esgota as tentativas da
// campanha.
func quietSpent(all []JobState, j JobState) bool {
	n := 0
	for _, o := range all {
		if o.MachineID == j.MachineID && o.Slot == j.Slot && o.State == jobs.StatePostponed && strings.Contains(o.Detail, jobs.ErrBusy.Error()) {
			n++
		}
	}
	return n >= jobs.MaxQuietAttempts
}

// closeApps põe o "fechar o programa com aviso" no job de terceiros, quando a campanha pede,
// a regra lista os processos (no Mac, quem sabe qual é o programa é o agente) e o agente sabe
// fazer. Senão, o job vai como sempre (adia).
func (e *Engine) closeApps(ctx context.Context, c *Campaign, id string, p *jobs.ThirdPartyParams) error {
	if c.CloseDelay == 0 || len(p.Processes) == 0 && p.Installer != jobs.InstallerInstallomator || e.CanCloseApps == nil {
		return nil
	}
	ok, err := e.CanCloseApps(ctx, id)
	if err != nil || !ok {
		return err
	}
	p.Close = &jobs.CloseApps{NoticeMinutes: int(c.CloseDelay / time.Minute)}
	return nil
}

// winUpdates monta o job do Windows: pela fonte da política e, se ela não serve por um motivo
// que a Microsoft resolve e a campanha pede, pela fonte Microsoft.
func (e *Engine) winUpdates(ctx context.Context, c *Campaign, id string, rep protocol.PatchScanReport, kbs []string) (jobs.WinUpdateParams, string, error) {
	if e.WinCache != nil {
		ok, err := e.WinCache(ctx, id)
		if err != nil {
			return jobs.WinUpdateParams{}, "", err
		}
		if ok {
			p, skip := jobs.CacheWinUpdates(rep, kbs)
			return p, skip, nil
		}
	}
	p, skip := e.policyWinUpdates(c, rep, kbs)
	return p, skip, nil
}

// policyWinUpdates: o job pela fonte da política, com a reserva da Microsoft se a campanha pede.
func (e *Engine) policyWinUpdates(c *Campaign, rep protocol.PatchScanReport, kbs []string) (jobs.WinUpdateParams, string) {
	p, skip := jobs.PolicyWinUpdates(rep, kbs)
	if skip == "" {
		// A política oferece hoje; se na hora não entregar (o KB sumiu do WSUS, o download
		// falha), o agente que sabe refaz pela Microsoft no mesmo job.
		if c.MicrosoftFallback && e.MicrosoftAllowed != nil && e.MicrosoftAllowed() &&
			rep.MicrosoftUpdate != nil && rep.MicrosoftUpdate.Available && rep.MicrosoftUpdate.InJob {
			p.Fallback = true
		}
		return p, skip
	}
	if !jobs.FallbackReason(skip) || !c.MicrosoftFallback {
		return p, skip
	}
	if e.MicrosoftAllowed == nil || !e.MicrosoftAllowed() {
		return p, skip + " (reserva da Microsoft desligada em Parâmetros)"
	}
	return jobs.MicrosoftWinUpdates(rep, kbs)
}

// Step avança todas as campanhas em andamento. Um erro numa não impede as outras.
func (e *Engine) Step(ctx context.Context, now time.Time) error {
	if _, err := e.Store.ExpireJobs(ctx, now); err != nil {
		return err
	}
	list, err := e.Store.RunningCampaigns(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, c := range list {
		if err := e.Advance(ctx, &c, now); err != nil {
			errs = append(errs, fmt.Errorf("campanha %d: %w", c.ID, err))
		}
	}
	return errors.Join(errs...)
}

// Advance leva a campanha o mais longe possível agora: cria os jobs da etapa atual (se
// ainda não criou), espera eles terminarem, observa, e passa para a etapa seguinte.
func (e *Engine) Advance(ctx context.Context, c *Campaign, now time.Time) error {
	// External providers own their operations and evidence. Never turn a Blueprint
	// association campaign into agent jobs, even if its worker is unavailable.
	if c.Provider != "" && c.Provider != "patchd_agent" {
		return nil
	}
	if c.State != StateRunning {
		return nil
	}
	if !c.Located() {
		// A campanha antiga, pelos grupos de implantação (removidos): não há mais como liberá-la.
		c.State, c.Detail, c.UpdatedAt = StateCanceled, "cancelada: os grupos de implantação foram removidos; crie a campanha por prédios e andares", now
		e.log(c, "campanha cancelada", "motivo", "sem escopo de prédios e andares")
		return e.save(ctx, c)
	}
	before := *c
	defer func() {
		if c.State != before.State || c.CurrentIdx != before.CurrentIdx || c.Detail != before.Detail || c.LaunchedIdx != before.LaunchedIdx {
			c.UpdatedAt = now
		}
	}()
	for steps := 0; steps <= c.StageCount()+1; steps++ {
		if c.LaunchedIdx < c.CurrentIdx {
			n, out, err := e.launch(ctx, c, now)
			if err != nil {
				return err
			}
			if c.State != StateRunning { // o lançamento pausou (sem janela, versão não pronta)
				return e.save(ctx, c)
			}
			note := StageNote(c.stage(), n, out)
			c.Notes = append(slices.Clone(c.Notes), note)
			e.log(c, "etapa liberada", "etapa", c.stage(), "jobs", n, "resumo", note)
		}
		list, err := e.Store.CampaignJobs(ctx, c.ID, c.CurrentIdx)
		if err != nil {
			return err
		}
		st := ringStatus(list, now, c.AutoResend)
		// O reenvio pedido pelo admin: os sem sucesso dos motivos escolhidos vão de novo.
		reasons, err := e.Store.TakeResend(ctx, c.ID)
		if err != nil {
			return err
		}
		if len(reasons) > 0 {
			var pick []JobState
			for _, f := range st.failedJobs {
				if slices.Contains(reasons, f.reason) {
					pick = append(pick, f.job)
				}
			}
			n, err := e.retry(ctx, c, pick, list, now)
			if err != nil {
				return err
			}
			c.Notes = append(slices.Clone(c.Notes), fmt.Sprintf("%s: reenvio pedido (%s): %d job(s) novo(s), %d dispensado(s) (a máquina já não precisa ou saiu do escopo)",
				c.stage(), strings.Join(reasons, ", "), n, len(pick)-n))
			e.log(c, "reenvio das falhas", "etapa", c.stage(), "motivos", reasons, "jobs", n)
			if c.State != StateRunning {
				return e.save(ctx, c)
			}
			if list, err = e.Store.CampaignJobs(ctx, c.ID, c.CurrentIdx); err != nil {
				return err
			}
			st = ringStatus(list, now, c.AutoResend)
		}
		if len(st.retry) > 0 {
			reissued, err := e.retry(ctx, c, st.retry, list, now)
			if err != nil {
				return err
			}
			if c.State != StateRunning { // a versão deixou de estar pronta, ou a etapa ficou sem janela
				return e.save(ctx, c)
			}
			st.open += reissued
		}
		if c.Wake {
			if err := e.wakeStep(ctx, c, list, now); err != nil {
				return err
			}
		}
		switch {
		case st.open > 0 || st.waiting > 0:
			c.Detail = fmt.Sprintf("%s: %d de %d job(s) em aberto", c.stage(), st.open+st.waiting, st.machines)
			if st.waiting > 0 {
				c.Detail += fmt.Sprintf("; %d adiada(s), nova tentativa a partir de %s UTC", st.waiting, st.next.UTC().Format("2006-01-02 15:04"))
			}
			return e.save(ctx, c)
		case len(st.failed) > 0 && c.AcceptedIdx != c.CurrentIdx:
			c.State = StatePaused
			// O resumo e o que fazer primeiro; a lista dos jobs (centenas, num parque grande) no fim.
			c.Detail = fmt.Sprintf("%s: %d job(s) sem sucesso (%s); retome (campaign resume) para aceitar e seguir. Jobs: %s",
				c.stage(), len(st.failed), st.failedSummary(), strings.Join(st.failed, ", "))
			e.log(c, "campanha pausada", "etapa", c.stage(), "sem_sucesso", len(st.failed))
			return e.save(ctx, c)
		case c.PilotStage(c.CurrentIdx) && c.AcceptedIdx != c.CurrentIdx && !slices.ContainsFunc(list, func(j JobState) bool { return j.State == jobs.StateDone }):
			// O piloto sem nenhum job concluído com sucesso não é evidência para liberar o resto
			// (ninguém precisou, as máquinas saíram do escopo, tudo dispensado): o admin decide.
			c.State = StatePaused
			c.Detail = fmt.Sprintf("%s: nenhum job do piloto terminou com sucesso (%d job(s) criado(s)); sem evidência para liberar as demais etapas. Confira as liberações e retome (campaign resume) para seguir mesmo assim, ou cancele",
				c.stage(), len(list))
			e.log(c, "campanha pausada", "etapa", c.stage(), "motivo", "piloto sem evidência")
			return e.save(ctx, c)
		}
		if c.RingDoneAt == nil {
			t := now
			c.RingDoneAt = &t
		}
		last := c.CurrentIdx == c.StageCount()-1
		if last {
			c.State, c.Detail = StateDone, fmt.Sprintf("todas as etapas concluídas (%s)", c.StagesText(false))
			e.log(c, "campanha concluída")
			return e.save(ctx, c)
		}
		until := c.RingDoneAt.Add(c.Observe)
		if len(list) > 0 && now.Before(until) {
			c.Detail = fmt.Sprintf("%s concluída; observando até %s UTC antes de liberar: %s", c.stage(), until.UTC().Format("2006-01-02 15:04"), c.StageLabel(c.CurrentIdx+1))
			return e.save(ctx, c)
		}
		// Etapa seguinte. Uma etapa sem nenhum job (ninguém com o que fazer) não tem o que observar.
		c.CurrentIdx++
		c.RingDoneAt = nil
	}
	return e.save(ctx, c)
}

// save grava o andamento. Se o admin mudou o estado no meio (pausou, cancelou), a
// gravação não acontece, e a decisão dele vale.
func (e *Engine) save(ctx context.Context, c *Campaign) error {
	_, err := e.Store.SaveCampaign(ctx, *c, StateRunning)
	return err
}

func (e *Engine) log(c *Campaign, msg string, args ...any) {
	if e.Logger != nil {
		e.Logger.Info(msg, append([]any{"campaign_id", c.ID, "campanha", c.Name}, args...)...)
	}
}

// launch cria os jobs da etapa atual: um por máquina da etapa (no update, só as que têm
// alguma das fontes pendente; no thirdparty, só as que o plano manda atualizar). out conta
// as máquinas que ficaram fora, por motivo.
func (e *Engine) launch(ctx context.Context, c *Campaign, now time.Time) (created int, out map[string]int, err error) {
	out = map[string]int{}
	if ok, err := e.ready(ctx, c, c.stage()+" não liberado"); err != nil || !ok {
		return 0, out, err
	}
	var machines []string
	var sc *stageCtx
	if sc, err = e.loadStage(ctx, c); err != nil {
		return 0, out, err
	}
	// Sem janela em algum prédio da etapa: nada sai (nem para os outros prédios), para a
	// etapa não ficar pela metade.
	if c.UseWindow {
		if missing := sc.missingWindows(); len(missing) > 0 {
			c.State = StatePaused
			c.Detail = fmt.Sprintf("%s não liberada: sem janela de manutenção ativa em %s; defina em Automação › Prédios e implantação e retome",
				c.stage(), strings.Join(missing, ", "))
			e.log(c, "campanha pausada", "etapa", c.stage(), "motivo", "prédio sem janela")
			return 0, out, nil
		}
	}
	// Idempotente: a máquina que já tem job nesta etapa (um lançamento interrompido no
	// meio) não recebe outro.
	have, err := e.Store.CampaignJobs(ctx, c.ID, c.CurrentIdx)
	if err != nil {
		return 0, out, err
	}
	done := map[string]bool{}
	for _, j := range have {
		done[j.MachineID] = true
	}
	for _, id := range sc.ids {
		if !done[id] {
			machines = append(machines, id)
		}
	}
	if c.Type == TypeThirdPartyAll {
		apps, notReady, err := e.readyApps(ctx)
		if err != nil {
			return 0, out, err
		}
		for _, r := range notReady {
			out[r]++
		}
		for _, id := range machines {
			if skip := sc.gate(id); skip != "" {
				out[skip]++
				continue
			}
			n, skips, err := e.issueApps(ctx, c, sc, id, apps, "", now)
			if err != nil {
				return created, out, err
			}
			if c.State != StateRunning {
				return created, out, nil
			}
			created += n
			for _, sk := range skips {
				out[sk]++
			}
		}
		c.LaunchedIdx = c.CurrentIdx
		return created, out, nil
	}
	for _, id := range machines {
		if skip := sc.gate(id); skip != "" {
			out[skip]++
			continue
		}
		ok, skip, err := e.issue(ctx, c, sc, id, now)
		switch {
		case err != nil:
			return created, out, err
		case c.State != StateRunning: // sem janela
			return created, out, nil
		case ok:
			created++
		default:
			out[skip]++
		}
	}
	c.LaunchedIdx = c.CurrentIdx
	return created, out, nil
}

// ready confere, no thirdparty, que a versão continua pronta (Aula 14.7): a aprovação manda
// a cada etapa e a cada nova tentativa. Não pronta: a campanha pausa com o motivo.
func (e *Engine) ready(ctx context.Context, c *Campaign, what string) (bool, error) {
	if c.Type != jobs.TypeThirdParty && c.Type != jobs.TypeInstall {
		return true, nil
	}
	reason := "o servidor está sem as regras de terceiros"
	if c.Type == jobs.TypeInstall {
		if l, ok := e.ThirdParty.(LinuxPlanner); ok {
			reason = l.LinuxReady(c.App)
		}
	} else if e.ThirdParty != nil {
		var err error
		if reason, err = e.ThirdParty.Ready(ctx, c.App, c.Version); err != nil {
			return false, err
		}
	}
	if reason == "" {
		return true, nil
	}
	c.State = StatePaused
	c.Detail = fmt.Sprintf("%s: %s; resolva e retome (campaign resume)", what, reason)
	e.log(c, "campanha pausada", "etapa", c.stage(), "motivo", reason)
	return false, nil
}

// issue cria o job de uma máquina na etapa atual; sem job, skip diz por quê. Uma etapa sem
// janela pausa a campanha (c.State muda).
func (e *Engine) issue(ctx context.Context, c *Campaign, sc *stageCtx, id string, now time.Time) (bool, string, error) {
	req := jobs.Request{MachineID: id, Type: c.Type, TTL: c.TTL, By: "campanha " + fmt.Sprint(c.ID),
		CampaignID: c.ID, CampaignIdx: c.CurrentIdx}
	switch c.Type {
	case TypeOSAll:
		return e.issueOSAll(ctx, c, sc, req, id, now)
	case jobs.TypeUpdate:
		items, found, err := e.Pending(ctx, id)
		if err != nil {
			return false, "", err
		}
		p := jobs.ParamsFromPending(items, c.Sources)
		if !found || len(p.Packages) == 0 {
			return false, "sem pendência aprovada", nil
		}
		if req.Params, err = json.Marshal(p); err != nil {
			return false, "", err
		}
	case jobs.TypeWinUpdate:
		// Os KBs da campanha que corrigem alguma CVE aprovada desta máquina (Aula 13.2: a
		// aprovação vale na hora em que a etapa é liberado) e que a busca dela mostra na fonte
		// da política (Aula 16.2: fonte falhando, nem tenta).
		items, found, err := e.Pending(ctx, id)
		if err != nil {
			return false, "", err
		}
		kbs := jobs.KBsInPending(items, c.Sources)
		if !found || len(kbs) == 0 {
			return false, "sem pendência aprovada", nil
		}
		if e.Scan == nil {
			return false, "sem busca", nil
		}
		rep, ok, err := e.Scan(ctx, id)
		if err != nil {
			return false, "", err
		}
		if !ok {
			return false, "sem busca", nil
		}
		p, skip, err := e.winUpdates(ctx, c, id, rep, kbs)
		if err != nil {
			return false, "", err
		}
		if skip != "" {
			return false, skip, nil
		}
		if req.Params, err = json.Marshal(p); err != nil {
			return false, "", err
		}
	case jobs.TypeReboot:
		// Aula 16.5: só quem a busca atual mostra com reinício pendente. O agente confere de
		// novo na hora; se já não houver, o job volta dispensado, não falho.
		if e.Scan == nil {
			return false, "sem busca", nil
		}
		rep, ok, err := e.Scan(ctx, id)
		if err != nil {
			return false, "", err
		}
		switch {
		case !ok:
			return false, "sem busca", nil
		case rep.Reboot == nil || rep.Reboot.Pending == nil:
			return false, "reinício pendente desconhecido", nil
		case !*rep.Reboot.Pending:
			return false, "sem reinício pendente", nil
		}
		if req.Params, err = jobs.RebootParamsJSON(c.RebootDelay); err != nil {
			return false, "", err
		}
	case jobs.TypeInstall:
		l, ok := e.ThirdParty.(LinuxPlanner)
		if !ok {
			return false, "servidor sem as regras de terceiros", nil
		}
		p, skip, err := l.LinuxJob(ctx, id, c.App)
		if err != nil || p == nil {
			return false, skip, err
		}
		if req.Params, err = json.Marshal(p); err != nil {
			return false, "", err
		}
	case jobs.TypeUninstall:
		p, skip, err := e.uninstallJob(ctx, c, id)
		if err != nil || p == nil {
			return false, skip, err
		}
		if req.Params, err = json.Marshal(p); err != nil {
			return false, "", err
		}
	case jobs.TypeThirdParty:
		p, skip, err := e.ThirdParty.Job(ctx, id, c.App, c.Version)
		if err != nil || p == nil {
			return false, skip, err
		}
		if err := e.closeApps(ctx, c, id, p); err != nil {
			return false, "", err
		}
		if req.Params, err = json.Marshal(p); err != nil {
			return false, "", err
		}
	}
	return e.send(ctx, c, sc, req, id, now)
}

// slot: a janela em que o job vale: a do prédio, ou o horário fixo. windowed falso: a campanha só tem prazo.
// ok falso: o prédio ficou sem janela, e a campanha pausou.
func (e *Engine) slot(c *Campaign, sc *stageCtx, id string, now time.Time) (start, end time.Time, windowed, ok bool) {
	switch {
	case c.UseWindow && sc != nil:
		w, found := sc.window(id)
		if !found {
			// A janela do prédio foi removida ou desativada no meio da campanha: nada sai fora
			// dela, nem em outro horário; a campanha espera o admin.
			c.State = StatePaused
			c.Detail = fmt.Sprintf("%s: %s sem janela de manutenção ativa; defina em Automação › Prédios e implantação e retome", c.stage(), sc.buildingName(id))
			e.log(c, "campanha pausada", "etapa", c.stage(), "motivo", "prédio sem janela")
			return start, end, false, false
		}
		start, end = w.Next(now, jobs.MinTTL)
		return start, end, true, true
	case c.Daily != nil:
		start, end = c.Daily.Next(now, jobs.MinTTL)
		return start, end, true, true
	}
	return start, end, false, true
}

// send cria o job pedido (na janela do prédio, ou do grupo na legada, se a campanha usa janela).
func (e *Engine) send(ctx context.Context, c *Campaign, sc *stageCtx, req jobs.Request, id string, now time.Time) (bool, string, error) {
	start, end, windowed, ok := e.slot(c, sc, id, now)
	if !ok {
		return false, "", nil
	}
	if windowed {
		req.NotBefore = start
		req.TTL = end.Sub(later(now, start))
	}
	return e.issueJob(ctx, c, req, now)
}

// issueJob assina e grava o job.
func (e *Engine) issueJob(ctx context.Context, c *Campaign, req jobs.Request, now time.Time) (bool, string, error) {
	if e.allow != nil {
		if skip := e.allow(req.Type, req.Params); skip != "" {
			return false, skip, nil
		}
	}
	if err := e.quiet(ctx, c, &req); err != nil {
		return false, "", err
	}
	rec, err := jobs.Issue(ctx, e.Store, e.Key, req, now)
	if err != nil {
		if errors.Is(err, jobs.ErrMachineUnavailable) {
			return false, "aposentada", nil
		}
		return false, "", err
	}
	if e.issued != nil {
		e.issued(rec)
	}
	return true, "", nil
}

// ringState: a etapa atual, máquina a máquina, pelo job mais recente de cada uma.
type ringState struct {
	machines, open, waiting int
	failed                  []string
	reasons                 map[string]int // sem sucesso por motivo: expirado, rejeitado, falhou...
	failedJobs              []failedJob    // os sem sucesso, para o reenvio pedido pelo admin
	retry                   []JobState     // adiados cujo intervalo passou
	next                    time.Time      // a próxima nova tentativa entre os que esperam
}

type failedJob struct {
	job    JobState
	reason string
}

// ScheduledMark: o começo do detalhe do job adiado porque o servidor só baixa o arquivo da
// Microsoft no horário configurado (docs/cache-windows.md). Depois dele vem a hora em que o
// horário abre, em UTC, entre colchetes.
const ScheduledMark = "o servidor baixa este arquivo da Microsoft no horário configurado"

// scheduledSlack: a nova tentativa sai este tanto depois de o horário abrir (o servidor ainda
// vai baixar; se não acabou, o agente espera o resto).
const scheduledSlack = 30 * time.Minute

var scheduledTime = regexp.MustCompile(`\[(\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}Z)\]`)

// scheduledAt: quando tentar de novo um job adiado pelo horário do cache; ok=false se o
// detalhe não é desse caso. O detalhe vem do agente: a hora só vale até 26 h depois do fim do
// job (um agente não consegue se adiar para sempre).
func scheduledAt(j JobState) (time.Time, bool) {
	i := strings.Index(j.Detail, ScheduledMark)
	if i < 0 || j.FinishedAt == nil {
		return time.Time{}, false
	}
	m := scheduledTime.FindStringSubmatch(j.Detail[i:])
	if m == nil {
		return time.Time{}, false
	}
	t, err := time.Parse(time.RFC3339, m[1])
	if err != nil {
		return time.Time{}, false
	}
	t = t.Add(scheduledSlack)
	if limit := j.FinishedAt.Add(26 * time.Hour); t.After(limit) {
		t = limit
	}
	return t, true
}

// RetryAt: a partir de quando o job adiado é pedido de novo.
func RetryAt(j JobState, now time.Time) time.Time {
	at := now
	if j.FinishedAt != nil {
		at = j.FinishedAt.Add(RetryAfter)
	}
	if j.Unblocked != nil && j.Unblocked.Before(at) { // tentar assim que fechar
		at = *j.Unblocked
	}
	// O servidor só baixa o arquivo da Microsoft no horário: tentar antes de ele abrir
	// só gastaria uma busca na máquina e uma das tentativas.
	if t, ok := scheduledAt(j); ok && t.After(at) {
		at = t
	}
	return at
}

func ringStatus(list []JobState, now time.Time, autoResend int) ringState {
	latest, attempts, fails := map[string]JobState{}, map[string]int{}, map[string]int{}
	for _, j := range list {
		k := j.MachineID + "\x00" + j.Slot // uma máquina com vários programas: cada um conta
		attempts[k]++
		if j.State == jobs.StateFailed || j.State == jobs.StateExpired {
			fails[k]++
		}
		if cur, ok := latest[k]; !ok || j.ID > cur.ID {
			latest[k] = j
		}
	}
	st := ringState{machines: len(latest)}
	for _, m := range slices.Sorted(maps.Keys(latest)) {
		j := latest[m]
		switch {
		case !jobs.Final(j.State):
			st.open++
		case j.State == jobs.StatePostponed && attempts[m] >= MaxAttempts:
			st.failed = append(st.failed, fmt.Sprintf("job %d adiado na tentativa %d de %d", j.ID, attempts[m], MaxAttempts))
			st.fail(j, ReasonPostponed)
		case (j.State == jobs.StateFailed || j.State == jobs.StateExpired) && fails[m] <= autoResend:
			// Reenvio automático: o expirado (máquina desligada) vai de novo já; o que falhou,
			// depois do intervalo.
			at := now
			if j.State == jobs.StateFailed && j.FinishedAt != nil {
				at = j.FinishedAt.Add(RetryAfter)
			}
			if now.Before(at) {
				st.waiting++
				if st.next.IsZero() || at.Before(st.next) {
					st.next = at
				}
				continue
			}
			st.retry = append(st.retry, j)
		case j.State == jobs.StatePostponed:
			at := RetryAt(j, now)
			if now.Before(at) {
				st.waiting++
				if st.next.IsZero() || at.Before(st.next) {
					st.next = at
				}
				continue
			}
			st.retry = append(st.retry, j)
		case j.State == jobs.StateDone, j.State == jobs.StateDismissed:
		default:
			st.failed = append(st.failed, fmt.Sprintf("job %d %s", j.ID, j.State))
			st.fail(j, j.State)
		}
	}
	return st
}

func (st *ringState) fail(j JobState, reason string) {
	if st.reasons == nil {
		st.reasons = map[string]int{}
	}
	st.reasons[reason]++
	st.failedJobs = append(st.failedJobs, failedJob{job: j, reason: reason})
}

// FailedByReason: os jobs sem sucesso da etapa (a lista de CampaignJobs), por
// motivo, como o motor conta (o último job de cada máquina; os que ainda vão ter reenvio
// automático não contam).
func FailedByReason(list []JobState, now time.Time, autoResend int) map[string]int {
	return ringStatus(list, now, autoResend).reasons
}

// failedSummary: "231 expirado, 14 rejeitado, 2 falhou", do motivo mais comum ao menos.
func (st ringState) failedSummary() string {
	keys := slices.Collect(maps.Keys(st.reasons))
	slices.SortFunc(keys, func(a, b string) int {
		if d := st.reasons[b] - st.reasons[a]; d != 0 {
			return d
		}
		return strings.Compare(a, b)
	})
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%d %s", st.reasons[k], k)
	}
	return strings.Join(parts, ", ")
}

// retry pede de novo às máquinas adiadas cujo intervalo passou. O plano é refeito: se a
// máquina não precisa mais (em dia, sem o programa, sem pendência), o adiado vira
// "dispensado" e ela sai da etapa resolvida. all: todos os jobs da etapa. Devolve quantos jobs
// novos foram criados.
func (e *Engine) retry(ctx context.Context, c *Campaign, list, all []JobState, now time.Time) (int, error) {
	if ok, err := e.ready(ctx, c, c.stage()+": nova tentativa suspensa"); err != nil || !ok {
		return 0, err
	}
	var sc *stageCtx
	if c.Located() && len(list) > 0 {
		var err error
		if sc, err = e.loadStage(ctx, c); err != nil {
			return 0, err
		}
	}
	created := 0
	var apps []AppVersion
	if c.Type == TypeThirdPartyAll {
		var err error
		if apps, _, err = e.readyApps(ctx); err != nil {
			return 0, err
		}
	}
	defer func() { c.quietSpent = false }()
	for _, j := range list {
		c.quietSpent = e.Quiet != nil && quietSpent(all, j)
		var ok bool
		var skip string
		var err error
		if skip = sc.gate(j.MachineID); skip != "" {
			// Saiu do escopo (mudou de prédio ou de andar): a nova tentativa não sai.
		} else if c.Type == TypeThirdPartyAll {
			// A nova tentativa é do mesmo programa (o slot), não de todos de novo.
			var n int
			var skips []string
			n, skips, err = e.issueApps(ctx, c, sc, j.MachineID, apps, j.Slot, now)
			ok = n > 0
			if !ok {
				skip = "o programa não está mais aprovado ou pronto"
				if len(skips) > 0 {
					skip = skips[0]
				}
			}
		} else {
			ok, skip, err = e.issue(ctx, c, sc, j.MachineID, now)
		}
		switch {
		case err != nil:
			return created, err
		case c.State != StateRunning:
			return created, nil
		case ok:
			created++
			e.log(c, "nova tentativa", "etapa", c.stage(), "machine_id", j.MachineID, "adiado", j.ID)
		default:
			if _, err := e.Store.DismissJob(ctx, j.ID, "nova tentativa dispensada: "+skip); err != nil {
				return created, err
			}
			e.log(c, "nova tentativa dispensada", "etapa", c.stage(), "machine_id", j.MachineID, "adiado", j.ID, "motivo", skip)
		}
	}
	return created, nil
}

// StageNote resume a liberação de uma etapa: "Piloto — Sede, 1º andar: 3 job(s); fora: 1 em dia".
func StageNote(label string, created int, out map[string]int) string {
	s := fmt.Sprintf("%s: %d job(s)", label, created)
	if len(out) == 0 {
		return s
	}
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(out)) {
		parts = append(parts, fmt.Sprintf("%d %s", out[k], k))
	}
	return s + "; fora: " + strings.Join(parts, ", ")
}

// Resume retoma uma campanha pausada. Se a etapa atual teve falhas, elas ficam aceitas.
func Resume(c *Campaign) error {
	if c.State != StatePaused {
		return fmt.Errorf("a campanha está %s, não pausada", c.State)
	}
	c.State = StateRunning
	if c.LaunchedIdx == c.CurrentIdx {
		c.AcceptedIdx = c.CurrentIdx
	}
	c.Detail = "retomada"
	return nil
}

func later(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

// issueMac: a encomenda da atualização do macOS (docs/macos.md). Vai já, mesmo com janela: o Mac a guarda e
// espera a hora, e só nela instala e reinicia sozinho, sem ninguém usando. Sem janela, ele nunca reinicia por
// conta própria: baixa, e a pessoa escolhe a hora.
func (e *Engine) issueMac(ctx context.Context, c *Campaign, sc *stageCtx, req jobs.Request, id string, now time.Time) (bool, string, error) {
	if e.MacUpdates == nil {
		return false, "sem instalação pelo patchd (macOS)", nil
	}
	list, skip, err := e.MacUpdates(ctx, id)
	if err != nil || len(list) == 0 {
		return false, skip, err
	}
	p := jobs.MacUpdateParams{Updates: list}
	if e.MacDeadline != nil {
		d := e.MacDeadline(now).UTC()
		p.Deadline = &d
	}
	start, end, windowed, ok := e.slot(c, sc, id, now)
	if !ok {
		return false, "", nil
	}
	if c.ID == 0 && p.Deadline != nil { // fora de campanha, o job dura o prazo da pessoa
		req.TTL = min(max(p.Deadline.Sub(now), jobs.MinTTL), jobs.MaxTTL)
	}
	if windowed {
		start, end = start.UTC(), end.UTC()
		p.Start, p.AloneUntil = &start, &end
		req.TTL = min(max(end.Sub(now), jobs.MinTTL), jobs.MaxTTL)
		if e.MacAuthority != nil {
			if p.MacAuthority, err = e.MacAuthority(ctx, id); err != nil {
				return false, "", err
			}
		}
	}
	req.Type = jobs.TypeMacUpdate
	if req.Params, err = json.Marshal(p); err != nil { // #nosec G117 -- a senha vai fechada para a caixa daquele Mac
		return false, "", err
	}
	return e.issueJob(ctx, c, req, now)
}

// issueOSAll: o job do sistema da máquina com todas as pendências aprovadas dela. Linux: os
// pacotes (até jobs.MaxPackages, as exploradas primeiro); Windows: os KBs que a fonte da
// política mostra (até jobs.MaxWinUpdates); macOS: a encomenda (issueMac).
func (e *Engine) issueOSAll(ctx context.Context, c *Campaign, sc *stageCtx, req jobs.Request, id string, now time.Time) (bool, string, error) {
	items, found, err := e.Pending(ctx, id)
	if err != nil {
		return false, "", err
	}
	if !found || len(items) == 0 {
		return false, "sem pendência aprovada", nil
	}
	if p := jobs.ParamsFromPendingAll(items); len(p.Packages) > 0 {
		if len(p.Packages) > jobs.MaxPackages {
			p.Packages = p.Packages[:jobs.MaxPackages] // o resto fica para a próxima campanha
		}
		req.Type = jobs.TypeUpdate
		if req.Params, err = json.Marshal(p); err != nil {
			return false, "", err
		}
		return e.send(ctx, c, sc, req, id, now)
	}
	kbs := jobs.KBsInPendingAll(items)
	if len(kbs) == 0 {
		return e.issueMac(ctx, c, sc, req, id, now)
	}
	if e.Scan == nil {
		return false, "sem busca", nil
	}
	rep, ok, err := e.Scan(ctx, id)
	if err != nil {
		return false, "", err
	}
	if !ok {
		return false, "sem busca", nil
	}
	if len(kbs) > jobs.MaxWinUpdates {
		kbs = kbs[:jobs.MaxWinUpdates]
	}
	p, skip, err := e.winUpdates(ctx, c, id, rep, kbs)
	if err != nil {
		return false, "", err
	}
	if skip != "" {
		return false, skip, nil
	}
	req.Type = jobs.TypeWinUpdate
	if req.Params, err = json.Marshal(p); err != nil {
		return false, "", err
	}
	return e.send(ctx, c, sc, req, id, now)
}

// readyApps: os programas aprovados que estão prontos agora (aprovação em vigor, instalador
// no cache). notReady: um resumo de cada um que ficou fora, para as notas da campanha.
func (e *Engine) readyApps(ctx context.Context) (apps []AppVersion, notReady []string, err error) {
	cat, ok := e.ThirdParty.(ThirdPartyCatalog)
	if e.ThirdParty == nil || !ok {
		return nil, []string{"servidor sem as regras de terceiros"}, nil
	}
	list, err := cat.Approved(ctx)
	if err != nil {
		return nil, nil, err
	}
	for _, a := range list {
		reason, err := e.ThirdParty.Ready(ctx, a.App, a.Version)
		if err != nil {
			return nil, nil, err
		}
		if reason != "" {
			notReady = append(notReady, a.App+" "+a.Version+" não pronto")
			continue
		}
		// Aprovado para o parque e também só para os Macs: o primeiro já leva os Macs junto, e dois pedidos seriam o mesmo. Se ele
		// não está pronto (falta o instalador do Windows), os Macs vão pela aprovação deles.
		if slices.ContainsFunc(apps, func(x AppVersion) bool { return x.slot() == a.slot() }) {
			continue
		}
		apps = append(apps, a)
	}
	return apps, notReady, nil
}

// issueApps cria um job por programa que a máquina tem em versão antiga. only: só esse programa
// (a nova tentativa de um adiado). skips: por que nenhum foi, quando nenhum foi.
func (e *Engine) issueApps(ctx context.Context, c *Campaign, sc *stageCtx, id string, apps []AppVersion, only string, now time.Time) (int, []string, error) {
	created := 0
	reasons := map[string]bool{}
	for _, a := range apps {
		if only != "" && a.slot() != only {
			continue
		}
		p, skip, err := e.ThirdParty.Job(ctx, id, a.App, a.Version)
		if err != nil {
			return created, nil, err
		}
		if p == nil {
			switch skip {
			case "", SkipNoProgram, SkipNoMacRule: // um programa só do Windows, num Mac, não é notícia
			case SkipNoInventory, SkipNoArch:
				// Da máquina, não do programa (Linux, sem inventário): conta uma vez.
				return 0, []string{skip}, nil
			default:
				reasons[a.App+": "+skip] = true
			}
			continue
		}
		req := jobs.Request{MachineID: id, Type: jobs.TypeThirdParty, TTL: c.TTL, By: "campanha " + fmt.Sprint(c.ID),
			CampaignID: c.ID, CampaignIdx: c.CurrentIdx}
		if err := e.closeApps(ctx, c, id, p); err != nil {
			return created, nil, err
		}
		if req.Params, err = json.Marshal(p); err != nil {
			return created, nil, err
		}
		ok, skip, err := e.send(ctx, c, sc, req, id, now)
		if err != nil {
			return created, nil, err
		}
		if c.State != StateRunning {
			return created, nil, nil
		}
		if ok {
			created++
		} else if skip != "" {
			reasons[skip] = true
		}
	}
	if created > 0 {
		return created, nil, nil
	}
	if len(reasons) == 0 {
		return 0, []string{"nenhum programa aprovado para atualizar"}, nil
	}
	return 0, slices.Sorted(maps.Keys(reasons)), nil
}
