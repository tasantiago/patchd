package agent

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// acceptedJobs são os jobs aceitos num check-in: os rescans e os updates. Os dois forçam a
// busca do ciclo, e os resultados só vão depois que ela for entregue.
type acceptedJobs struct {
	rescans    []int64
	updates    []acceptedUpdate
	reboots    []acceptedReboot
	thirdParty []acceptedThirdParty
	uninstalls []acceptedUninstall
	adds       []acceptedAdd // docs/linux.md
	winUpdates []acceptedWinUpdate
	macUpdates []acceptedMacUpdate // docs/macos.md
	bios       []acceptedBIOS
	scripts    []acceptedScript
	// docs/bios-config.md
	biosSettings []acceptedBIOSSettings
	biosBoot     []acceptedBIOSBoot
	// docs/wake-on-lan.md, Aula 22.2
	wakes []acceptedWake
	// screens: a Tela remota (docs/tela-remota.md).
	screens []acceptedScreen
	// neighbors: a varredura da rede da máquina (docs/vizinhos.md): o ID de cada job.
	neighbors []int64
	// Perguntas ao parque: respondidas na hora, o resultado sai antes da busca.
	queries []acceptedQuery
	// diagnoses: os diagnósticos do atendimento (docs/diagnostico.md): o ID de cada job.
	diagnoses []int64
	// quickFixes: as correções rápidas do atendimento (docs/correcoes-rapidas.md).
	quickFixes []acceptedQuickFix
	messages   []acceptedMessage // recados da TI na tela (docs/mensagem.md)
	isolations []acceptedIsolate // isolar da rede, ou voltar (docs/isolar.md)
	// a senha do administrador de fábrica (docs/admin-local.md)
	localAdmins []acceptedLocalAdmin
	// ligar a conta de fábrica durante um atendimento
	localAdminsOn []acceptedLocalAdminOn
	tempAdmins    []acceptedTempAdmin
	fileVaults    []acceptedFileVault // docs/filevault.md
	// Limpeza de temporários.
	cleanups []acceptedCleanup
	// Desligar (Aula 22.3): o ID de cada job.
	shutdowns []int64
	// Terminal do administrador (docs/terminal.md).
	commands []acceptedCommand
	// asks: os pedidos de permissão do terminal pelo Telegram, perguntados antes dos comandos.
	asks []acceptedAsk
}

type acceptedAsk struct {
	id int64
	p  jobs.TerminalAskParams
}

type acceptedCommand struct {
	id int64
	p  jobs.CommandParams
}

type acceptedCleanup struct {
	id int64
	p  jobs.CleanupParams
}

type acceptedMessage struct {
	id int64
	p  jobs.MessageParams
}

type acceptedTempAdmin struct {
	id int64
	p  jobs.TempAdminParams
}

type acceptedFileVault struct {
	id int64
	p  jobs.FileVaultParams
}

type acceptedLocalAdmin struct {
	id int64
	p  jobs.LocalAdminParams
}

type acceptedLocalAdminOn struct {
	id int64
	p  jobs.LocalAdminOnParams
}

type acceptedIsolate struct {
	id int64
	p  jobs.IsolateParams
}

type acceptedQuickFix struct {
	id int64
	p  jobs.QuickFixParams
}

type acceptedQuery struct {
	id int64
	p  jobs.QueryParams
}

type acceptedWake struct {
	id int64
	p  jobs.WakeOnLANParams
}

type acceptedScreen struct {
	id int64
	p  jobs.ScreenParams
}

type acceptedBIOSSettings struct {
	id int64
	p  jobs.BIOSSettingsParams
}

type acceptedBIOSBoot struct {
	id int64
	p  jobs.BIOSBootParams
}

type acceptedScript struct {
	id int64
	p  jobs.ScriptParams
}

type acceptedBIOS struct {
	id int64
	p  jobs.BIOSPasswordParams
}

type acceptedMacUpdate struct {
	id int64
	p  jobs.MacUpdateParams
}

type acceptedWinUpdate struct {
	id int64
	p  jobs.WinUpdateParams
}

type acceptedUninstall struct {
	id int64
	p  jobs.UninstallParams
}

type acceptedAdd struct {
	id int64
	p  jobs.InstallParams
}

type acceptedThirdParty struct {
	id int64
	p  jobs.ThirdPartyParams
}

type acceptedReboot struct {
	id    int64
	delay time.Duration
	quiet bool // não reinicia no meio de uma reunião
	asked bool // a TI pediu, com ou sem reinício pendente (docs/macos.md)
	force bool
	into  string // a tela em que o computador para
}

type acceptedUpdate struct {
	id   int64
	pkgs []jobs.Package
}

func (j acceptedJobs) forceScan() bool {
	return len(j.rescans) > 0 || len(j.updates) > 0 || len(j.winUpdates) > 0 || len(j.macUpdates) > 0
}

// acceptJobs confere os jobs recebidos no check-in (Aula 8.1). Os recusados viram resultado
// "rejeitado", com o motivo.
func (a *Agent) acceptJobs(received []protocol.SignedJob, state *State) acceptedJobs {
	var acc acceptedJobs
	for _, env := range received {
		keys := []ed25519.PublicKey{a.JobKey}
		if a.JobKeyNext != nil {
			keys = append(keys, a.JobKeyNext)
		}
		j, err := jobs.VerifyAny(keys, env, a.MachineID, a.now(), state.LastJobID)
		if err != nil {
			id := jobs.ID(env)
			a.Logger.Warn("job recusado", "job_id", id, "reason", err.Error())
			if id > 0 {
				a.queueJobResult(state, id, protocol.JobResultRejected, err.Error())
			}
			continue
		}
		state.LastJobID = j.ID
		switch j.Type {
		case jobs.TypeRescan:
			a.Logger.Info("job aceito: busca de atualizações agora", "job_id", j.ID)
			acc.rescans = append(acc.rescans, j.ID)
		case jobs.TypeUpdate:
			p, _ := jobs.ParseUpdateParams(j.Params) // o Verify já conferiu
			if a.Install == nil {
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", "este sistema não instala pacotes pelo patchd")
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, "este sistema não instala pacotes pelo patchd (só Linux, por enquanto)")
				continue
			}
			a.Logger.Info("job aceito: atualizar pacotes", "job_id", j.ID, "packages", strings.Join(p.Names(), ","))
			acc.updates = append(acc.updates, acceptedUpdate{id: j.ID, pkgs: p.Packages})
		case jobs.TypeReboot:
			// O Verify já conferiu. Com a hora escolhida pelo usuário (Aula 17.6), espera até ela.
			p, _ := jobs.ParseRebootParams(j.Params)
			delay := p.DelayAt(a.now())
			if a.holdForCall(state, j.ID, p.Quiet) {
				continue
			}
			a.Logger.Info("job aceito: reiniciar com aviso", "job_id", j.ID, "delay", delay.String())
			acc.reboots = append(acc.reboots, acceptedReboot{id: j.ID, delay: delay, quiet: p.Quiet, asked: p.Asked, force: p.Force, into: p.Into})
		case jobs.TypeThirdParty:
			p, _ := jobs.ParseThirdPartyParams(j.Params) // o Verify já conferiu
			if a.ThirdParty == nil {
				why := "este sistema não instala programas de terceiros pelo patchd (só Windows)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			if a.holdForCall(state, j.ID, p.Quiet) {
				continue
			}
			a.Logger.Info("job aceito: instalar programa de terceiros", "job_id", j.ID, "app", p.App, "version", p.Version,
				"installer", p.Installer)
			acc.thirdParty = append(acc.thirdParty, acceptedThirdParty{id: j.ID, p: p})
		case jobs.TypeUninstall:
			p, _ := jobs.ParseUninstallParams(j.Params) // o Verify já conferiu
			if a.Uninstall == nil {
				why := "este sistema não remove programas pelo patchd (só Windows)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: remover programa", "job_id", j.ID, "programa", p.Name, "versao", p.Version, "metodo", p.Method)
			acc.uninstalls = append(acc.uninstalls, acceptedUninstall{id: j.ID, p: p})
		case jobs.TypeInstall:
			p, _ := jobs.ParseInstallParams(j.Params) // o Verify já conferiu
			if a.AddProgram == nil {
				why := "este sistema não instala programas dos repositórios pelo patchd (só o Linux)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: instalar programa", "job_id", j.ID, "programa", p.Name, "app", p.App)
			acc.adds = append(acc.adds, acceptedAdd{id: j.ID, p: p})
		case jobs.TypeScript:
			p, _ := jobs.ParseScriptParams(j.Params) // o Verify já conferiu
			if a.Script == nil {
				why := "este agente não executa bundles de script"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: executar bundle de script", "job_id", j.ID, "bundle", p.Bundle, "entry", p.Entry,
				"runner", p.Runner)
			acc.scripts = append(acc.scripts, acceptedScript{id: j.ID, p: p})
		case jobs.TypeWinUpdate:
			p, _ := jobs.ParseWinUpdateParams(j.Params) // o Verify já conferiu
			if a.WinUpdate == nil {
				why := "este sistema não instala atualizações do Windows (só o agente do Windows)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			if a.holdForCall(state, j.ID, p.Quiet) {
				continue
			}
			a.Logger.Info("job aceito: instalar atualizações do Windows", "job_id", j.ID, "updates", strings.Join(p.Labels(), ","))
			acc.winUpdates = append(acc.winUpdates, acceptedWinUpdate{id: j.ID, p: p})
		case jobs.TypeMacUpdate:
			p, _ := jobs.ParseMacUpdateParams(j.Params) // o Verify já conferiu
			if a.MacUpdate == nil {
				why := "este sistema não instala atualizações da Apple (só o agente do macOS)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: cuidar da atualização da Apple", "job_id", j.ID, "updates", strings.Join(p.Labels(), ","))
			acc.macUpdates = append(acc.macUpdates, acceptedMacUpdate{id: j.ID, p: p})
		case jobs.TypeBIOSPassword:
			p, _ := jobs.ParseBIOSPasswordParams(j.Params) // o Verify já conferiu
			if a.BIOSPassword == nil {
				why := "este agente não grava a senha da BIOS (só o agente do Windows, com a caixa de cifragem)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: gravar a senha de administrador da BIOS", "job_id", j.ID, "guarda", p.Guard, "fabricante", p.Vendor)
			acc.bios = append(acc.bios, acceptedBIOS{id: j.ID, p: p})
		case jobs.TypeBIOSSettings:
			p, _ := jobs.ParseBIOSSettingsParams(j.Params) // o Verify já conferiu
			if a.BIOSSettings == nil {
				why := "este agente não altera configurações da BIOS (só o agente do Windows, com a caixa de cifragem)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: alterar configurações da BIOS", "job_id", j.ID, "fabricante", p.Vendor, "alteracoes", len(p.Changes))
			acc.biosSettings = append(acc.biosSettings, acceptedBIOSSettings{id: j.ID, p: p})
		case jobs.TypeBIOSBoot:
			p, _ := jobs.ParseBIOSBootParams(j.Params) // o Verify já conferiu
			if a.BIOSBoot == nil {
				why := "este computador não deixa o sistema mexer na ordem de inicialização (só em UEFI, no Windows e no Linux)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: mudar a ordem de inicialização", "job_id", j.ID, "primeiro", p.First, "entradas", len(p.Order))
			acc.biosBoot = append(acc.biosBoot, acceptedBIOSBoot{id: j.ID, p: p})
		case jobs.TypeWakeOnLAN:
			p, _ := jobs.ParseWakeOnLANParams(j.Params) // o Verify já conferiu
			if a.WakeOnLAN == nil {
				why := "este agente não manda o pacote mágico"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: ligar outra máquina pela rede", "job_id", j.ID, "maquina", p.Target, "rede", p.Network, "macs", len(p.MACs))
			acc.wakes = append(acc.wakes, acceptedWake{id: j.ID, p: p})
		case jobs.TypeNeighbors:
			if a.NeighborsJob == nil {
				why := "este agente não varre a rede (agente anterior)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: varrer a rede da máquina (vizinhos)", "job_id", j.ID)
			acc.neighbors = append(acc.neighbors, j.ID)
		case jobs.TypeScreen:
			p, _ := jobs.ParseScreenParams(j.Params) // o Verify já conferiu
			if a.ScreenJob == nil {
				why := "este agente não tem a Tela remota (só o agente do Windows, e não o instalado com -no-tela)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: tela remota (com a pergunta a quem está na máquina)", "job_id", j.ID, "por", p.By, "modo", p.Mode, "motivo", p.Reason)
			acc.screens = append(acc.screens, acceptedScreen{id: j.ID, p: p})
		case jobs.TypeCommand:
			p, _ := jobs.ParseCommandParams(j.Params) // o Verify já conferiu
			if a.Command == nil {
				why := "o terminal está desligado nesta máquina (agente instalado com -no-terminal)"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			// O texto do comando vai para o log da máquina: quem a administra vê o que rodou nela.
			a.Logger.Warn("job aceito: comando do terminal do administrador", "job_id", j.ID, "shell", p.Shell, "comando", p.Command)
			acc.commands = append(acc.commands, acceptedCommand{id: j.ID, p: p})
		case jobs.TypeTerminalAsk:
			p, _ := jobs.ParseTerminalAskParams(j.Params) // o Verify já conferiu
			if why := a.terminalAskRefusal(p); why != "" {
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: pedido do suporte para rodar comandos (a pergunta vai para a tela)", "job_id", j.ID, "por", p.By, "motivo", p.Reason)
			acc.asks = append(acc.asks, acceptedAsk{id: j.ID, p: p})
		case jobs.TypeShutdown:
			if a.Shutdown == nil || a.LoggedUsers == nil {
				why := "este sistema não desliga pelo patchd"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: desligar se ninguém estiver conectado", "job_id", j.ID)
			acc.shutdowns = append(acc.shutdowns, j.ID)
		case jobs.TypeCleanup:
			p, _ := jobs.ParseCleanupParams(j.Params) // o Verify já conferiu
			if a.Cleanup == nil {
				why := "este agente não faz limpeza de temporários"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: limpeza de temporários", "job_id", j.ID, "itens", strings.Join(p.Items, ","))
			acc.cleanups = append(acc.cleanups, acceptedCleanup{id: j.ID, p: p})
		case jobs.TypeQuery:
			p, _ := jobs.ParseQueryParams(j.Params) // o Verify já conferiu
			if a.Query == nil {
				why := "este agente não responde perguntas ao parque"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: pergunta ao parque", "job_id", j.ID, "sensor", p.Sensor)
			acc.queries = append(acc.queries, acceptedQuery{id: j.ID, p: p})
		case jobs.TypeQuickFix:
			p, _ := jobs.ParseQuickFixParams(j.Params) // o Verify já conferiu
			if a.QuickFix == nil {
				why := "este agente não faz correções rápidas"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: correção rápida", "job_id", j.ID, "correcao", p.Fix)
			acc.quickFixes = append(acc.quickFixes, acceptedQuickFix{id: j.ID, p: p})
		case jobs.TypeIsolate:
			p, _ := jobs.ParseIsolateParams(j.Params) // o Verify já conferiu
			if a.Isolate == nil {
				why := "este computador não isola a rede pelo patchd"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: isolamento da rede", "job_id", j.ID, "voltar", p.Release, "ate", p.Until)
			acc.isolations = append(acc.isolations, acceptedIsolate{id: j.ID, p: p})
		case jobs.TypeLocalAdmin:
			p, _ := jobs.ParseLocalAdminParams(j.Params) // o Verify já conferiu
			if a.LocalAdmin == nil {
				why := "este computador não troca a senha do administrador local"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: senha do administrador local", "job_id", j.ID, "guarda", p.Guard)
			acc.localAdmins = append(acc.localAdmins, acceptedLocalAdmin{id: j.ID, p: p})
		case jobs.TypeLocalAdminOn:
			p, _ := jobs.ParseLocalAdminOnParams(j.Params) // o Verify já conferiu
			if a.LocalAdminOn == nil {
				why := "este computador não liga a conta do administrador local"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: ligar a conta do administrador local", "job_id", j.ID, "guarda", p.Guard, "segundos", p.Seconds)
			acc.localAdminsOn = append(acc.localAdminsOn, acceptedLocalAdminOn{id: j.ID, p: p})
		case jobs.TypeTempAdmin:
			p, _ := jobs.ParseTempAdminParams(j.Params) // o Verify já conferiu
			if a.TempAdmin == nil {
				why := "este computador não dá administrador por tempo limitado"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: administrador por tempo limitado", "job_id", j.ID, "conta", p.Account, "minutos", p.Minutes)
			acc.tempAdmins = append(acc.tempAdmins, acceptedTempAdmin{id: j.ID, p: p})
		case jobs.TypeFileVault:
			p, _ := jobs.ParseFileVaultParams(j.Params) // o Verify já conferiu
			if a.FileVault == nil {
				why := "este computador não tem o FileVault"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Warn("job aceito: FileVault", "job_id", j.ID, "pedido", p.Action)
			acc.fileVaults = append(acc.fileVaults, acceptedFileVault{id: j.ID, p: p})
		case jobs.TypeMessage:
			p, _ := jobs.ParseMessageParams(j.Params) // o Verify já conferiu
			if a.Message == nil {
				why := "este agente não mostra recados na tela"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: recado na tela", "job_id", j.ID, "by", p.By)
			acc.messages = append(acc.messages, acceptedMessage{id: j.ID, p: p})
		case jobs.TypeDiagnose:
			if a.Diagnose == nil {
				why := "este agente não faz o diagnóstico da máquina"
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
				continue
			}
			a.Logger.Info("job aceito: diagnóstico da máquina (só leitura)", "job_id", j.ID)
			acc.diagnoses = append(acc.diagnoses, j.ID)
		case jobs.TypeServerURL:
			p, _ := jobs.ParseServerURLParams(j.Params) // o Verify já conferiu
			reject := func(why string) {
				a.Logger.Warn("job recusado", "job_id", j.ID, "reason", why)
				a.queueJobResult(state, j.ID, protocol.JobResultRejected, why)
			}
			switch {
			case a.SaveServerURL == nil:
				reject("este agente não troca de endereço")
			case state.PendingServerMove != nil:
				reject(fmt.Sprintf("já há uma troca de endereço pendente (job %d)", state.PendingServerMove.JobID))
			case strings.EqualFold(a.Client.BaseURL, p.URL):
				// Já usa: o resultado vai pelo endereço atual, que é o pedido.
				a.Logger.Info("job aceito: o agente já usa o endereço pedido", "job_id", j.ID, "url", p.URL)
				a.queueJobResult(state, j.ID, protocol.JobResultOK, "o agente já usa "+p.URL)
			default:
				a.Logger.Info("job aceito: trocar o endereço do servidor", "job_id", j.ID, "from", a.Client.BaseURL, "to", p.URL)
				state.PendingServerMove = &PendingServerMove{JobID: j.ID, URL: p.URL}
			}
		}
	}
	return acc
}

// runUpdates instala os pacotes dos jobs update, um job por vez, e devolve os resultados,
// que vão para a fila depois da busca (o servidor confere o efeito por ela).
func (a *Agent) runUpdates(ctx context.Context, updates []acceptedUpdate) []PendingJobResult {
	var out []PendingJobResult
	for _, u := range updates {
		a.Logger.Info("instalação iniciada", "job_id", u.id, "packages", len(u.pkgs))
		start := a.now()
		detail, err := a.Install(ctx, u.id, u.pkgs)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrNotPending):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", u.id, "reason", detail)
		case err != nil:
			status = protocol.JobResultFailed
			detail = strings.TrimSpace(err.Error() + " " + detail)
			a.Logger.Error("instalação falhou", "job_id", u.id, "error", detail)
		default:
			a.Logger.Info("instalação concluída", "job_id", u.id, "detail", detail,
				"duration", a.now().Sub(start).Round(time.Second).String())
		}
		out = append(out, PendingJobResult{ID: u.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runWinUpdates instala as atualizações dos jobs windows_update, um job por vez (Aula
// 16.1). Os resultados vão depois da busca, que mostra o efeito ao servidor.
func (a *Agent) runWinUpdates(ctx context.Context, list []acceptedWinUpdate) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		a.Logger.Info("instalação de atualizações do Windows iniciada", "job_id", j.id, "updates", strings.Join(j.p.Labels(), ","))
		start := a.now()
		detail, err := a.WinUpdate(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrNotPending):
			status, detail = protocol.JobResultRejected, joinDetail(err.Error(), detail)
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case errors.Is(err, jobs.ErrRetry):
			status, detail = protocol.JobResultPostponed, joinDetail(err.Error(), detail)
			a.Logger.Warn("instalação de atualizações do Windows adiada", "job_id", j.id, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
			a.Logger.Error("instalação de atualizações do Windows falhou", "job_id", j.id, "error", detail)
		default:
			a.Logger.Info("instalação de atualizações do Windows concluída", "job_id", j.id, "detail", detail,
				"duration", a.now().Sub(start).Round(time.Second).String())
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runMacUpdates entrega as encomendas de atualização da Apple a quem cuida delas (docs/macos.md). A
// resposta é sobre a encomenda; o andamento vai no estado de cada check-in.
func (a *Agent) runMacUpdates(ctx context.Context, list []acceptedMacUpdate) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		detail, err := a.MacUpdate(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrNotPending), errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
			a.Logger.Error("atualização da Apple: a encomenda não foi aceita", "job_id", j.id, "error", detail)
		default:
			a.Logger.Info("atualização da Apple encomendada", "job_id", j.id, "detail", detail)
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runThirdParty executa os jobs thirdparty, um por vez (Aula 14.4). ran diz se algum
// instalador chegou a rodar: só então o inventário pode ter mudado (Aula 14.5).
func (a *Agent) runThirdParty(ctx context.Context, list []acceptedThirdParty) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		a.Logger.Info("instalação de terceiros iniciada", "job_id", j.id, "app", j.p.App, "version", j.p.Version)
		start := a.now()
		detail, err := a.ThirdParty(ctx, j.id, j.p)
		if !errors.Is(err, jobs.ErrRefused) && !errors.Is(err, jobs.ErrNotStarted) {
			ran = true
		}
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, joinDetail(err.Error(), detail)
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case errors.Is(err, jobs.ErrRetry):
			// Aula 14.9: programa aberto, outro instalador rodando: não é falha, é "agora não".
			status, detail = protocol.JobResultPostponed, joinDetail(err.Error(), detail)
			a.Logger.Warn("instalação de terceiros adiada", "job_id", j.id, "app", j.p.App, "reason", detail)
			if errors.Is(err, jobs.ErrProgramOpen) { // tentar assim que fechar
				names := j.p.Processes
				if open := (*jobs.OpenError)(nil); errors.As(err, &open) {
					names = open.Names
				}
				a.watchBlocked(j.id, names)
			}
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
			a.Logger.Error("instalação de terceiros falhou", "job_id", j.id, "app", j.p.App, "error", detail)
		default:
			a.Logger.Info("instalação de terceiros concluída", "job_id", j.id, "app", j.p.App, "detail", detail,
				"duration", a.now().Sub(start).Round(time.Second).String())
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runAdds instala os programas pedidos, um por vez. ran diz se algum pode ter mudado o computador.
func (a *Agent) runAdds(ctx context.Context, list []acceptedAdd) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		a.Logger.Info("instalação de programa iniciada", "job_id", j.id, "programa", j.p.Name)
		start := a.now()
		detail, err := a.AddProgram(ctx, j.id, j.p)
		ran = ran || !errors.Is(err, jobs.ErrRefused)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, joinDetail(err.Error(), detail)
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case errors.Is(err, jobs.ErrRetry):
			status, detail = protocol.JobResultPostponed, joinDetail(err.Error(), detail)
			a.Logger.Warn("instalação de programa adiada", "job_id", j.id, "programa", j.p.Name, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
			a.Logger.Error("instalação de programa falhou", "job_id", j.id, "programa", j.p.Name, "error", detail)
		default:
			a.Logger.Info("instalação de programa concluída", "job_id", j.id, "programa", j.p.Name, "detail", detail,
				"duration", a.now().Sub(start).Round(time.Second).String())
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runUninstalls remove os programas, um por vez. ran diz se algum desinstalador chegou a
// rodar: só então o inventário pode ter mudado.
func (a *Agent) runUninstalls(ctx context.Context, list []acceptedUninstall) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		a.Logger.Info("remoção de programa iniciada", "job_id", j.id, "programa", j.p.Name, "versao", j.p.Version)
		start := a.now()
		detail, err := a.Uninstall(ctx, j.id, j.p)
		if !errors.Is(err, jobs.ErrRefused) && !errors.Is(err, jobs.ErrNotStarted) {
			ran = true
		}
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, joinDetail(err.Error(), detail)
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case errors.Is(err, jobs.ErrRetry):
			status, detail = protocol.JobResultPostponed, joinDetail(err.Error(), detail)
			a.Logger.Warn("remoção de programa adiada", "job_id", j.id, "programa", j.p.Name, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
			a.Logger.Error("remoção de programa falhou", "job_id", j.id, "programa", j.p.Name, "error", detail)
		default:
			a.Logger.Info("remoção de programa concluída", "job_id", j.id, "programa", j.p.Name, "detail", detail,
				"duration", a.now().Sub(start).Round(time.Second).String())
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runScripts executa os bundles de script (Aula 23.8), um por vez. ran diz se algum script
// chegou a rodar: só então o inventário de depois interessa (um script pode ter instalado
// ou removido programa).
func (a *Agent) runScripts(ctx context.Context, list []acceptedScript) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		a.Logger.Info("execução de script iniciada", "job_id", j.id, "bundle", j.p.Bundle, "entry", j.p.Entry)
		start := a.now()
		detail, err := a.Script(ctx, j.id, j.p)
		if !errors.Is(err, jobs.ErrRefused) && !errors.Is(err, jobs.ErrNotStarted) {
			ran = true
		}
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, joinDetail(err.Error(), detail)
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
			a.Logger.Error("execução de script falhou", "job_id", j.id, "bundle", j.p.Bundle, "error", detail)
		default:
			a.Logger.Info("execução de script concluída", "job_id", j.id, "bundle", j.p.Bundle,
				"duration", a.now().Sub(start).Round(time.Second).String())
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runBIOS grava a senha da BIOS (Aula 21.5), um job por vez. ran diz se o fabricante chegou
// a ser chamado: só então o inventário de depois interessa.
func (a *Agent) runBIOS(ctx context.Context, list []acceptedBIOS) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		detail, err := a.BIOSPassword(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case errors.Is(err, jobs.ErrBIOSUncertain):
			ran = true
			status, detail = protocol.JobResultFailed, jobs.BIOSUncertain+err.Error()
			a.Logger.Error("senha da BIOS: resultado incerto", "job_id", j.id, "error", err.Error())
		case err != nil:
			ran = true
			status, detail = protocol.JobResultFailed, err.Error()
			a.Logger.Error("senha da BIOS não gravada", "job_id", j.id, "error", detail)
		default:
			ran = true
			a.Logger.Info("senha da BIOS gravada", "job_id", j.id, "guarda", j.p.Guard, "detail", detail)
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runBIOSSettings altera configurações da BIOS (docs/bios-config.md), um job por vez. ran diz
// se alguma escrita pode ter acontecido: só então o inventário de depois interessa.
func (a *Agent) runBIOSSettings(ctx context.Context, list []acceptedBIOSSettings) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		detail, err := a.BIOSSettings(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case err != nil:
			ran = true
			status, detail = protocol.JobResultFailed, err.Error()
			a.Logger.Error("configurações da BIOS: nem todas gravadas", "job_id", j.id, "detail", detail)
		default:
			ran = true
			a.Logger.Info("configurações da BIOS alteradas", "job_id", j.id, "detail", detail)
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runBIOSBoot reordena a inicialização da placa, um job por vez. ran diz se a placa pode ter mudado.
func (a *Agent) runBIOSBoot(ctx context.Context, list []acceptedBIOSBoot) (out []PendingJobResult, ran bool) {
	for _, j := range list {
		detail, err := a.BIOSBoot(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case err != nil:
			ran = true
			status, detail = protocol.JobResultFailed, err.Error()
			a.Logger.Error("ordem de inicialização não mudou", "job_id", j.id, "detail", detail)
		default:
			ran = true
			a.Logger.Info("ordem de inicialização", "job_id", j.id, "detail", detail)
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out, ran
}

// runWakeOnLAN manda o pacote mágico de cada job (docs/wake-on-lan.md, Aula 22.2).
func (a *Agent) runWakeOnLAN(ctx context.Context, list []acceptedWake) (out []PendingJobResult) {
	for _, j := range list {
		detail, err := a.WakeOnLAN(ctx, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
			a.Logger.Error("pacote mágico não enviado", "job_id", j.id, "error", detail)
		default:
			a.Logger.Info("pacote mágico enviado", "job_id", j.id, "maquina", j.p.Target, "detail", detail)
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runNeighbors executa os jobs vizinhos: a varredura da rede da máquina (uma vez só, mesmo
// com dois pedidos no mesmo ciclo).
func (a *Agent) runNeighbors(ctx context.Context, ids []int64) (out []PendingJobResult) {
	detail, err := a.NeighborsJob(ctx)
	status := protocol.JobResultOK
	if err != nil {
		status, detail = protocol.JobResultFailed, err.Error()
		a.Logger.Error("vizinhos: a varredura falhou", "error", detail)
	} else {
		a.Logger.Warn("vizinhos: rede varrida", "detail", detail)
	}
	for _, id := range ids {
		out = append(out, PendingJobResult{ID: id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runScreens executa os jobs tela: a pergunta na tela e, com o sim, a sessão em segundo plano.
func (a *Agent) runScreens(ctx context.Context, list []acceptedScreen) (out []PendingJobResult) {
	for _, j := range list {
		detail, err := a.ScreenJob(ctx, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
			a.Logger.Warn("job recusado", "job_id", j.id, "reason", detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
			a.Logger.Error("tela remota: não abriu", "job_id", j.id, "error", detail)
		default:
			a.Logger.Warn("tela remota", "job_id", j.id, "detail", detail)
		}
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// joinDetail junta o erro e o detalhe (o que o instalador disse antes de falhar).
func joinDetail(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, "; ")
}

// resendInventory coleta e envia o inventário de depois da instalação. Se não der, os
// resultados esperam o próximo ciclo, em que o inventário vai primeiro (InventoryFirst).
func (a *Agent) resendInventory(ctx context.Context, state *State) {
	inv, err := a.Inventory(ctx)
	if err != nil {
		a.Logger.Warn("inventário de depois da instalação não coletado; os resultados esperam o próximo ciclo", "error", err)
		state.InventoryFirst = true
		return
	}
	r, err := a.Client.SendInventory(ctx, inv)
	if out := a.classify(err, "envio do inventário de depois da instalação"); out != outcomeOK {
		state.InventoryFirst = true
		return
	}
	a.Logger.Info("inventário de depois da instalação enviado", "status", r.Status, "hash", r.Hash)
}

func (a *Agent) queueJobResult(state *State, id int64, status, detail string) {
	state.PendingJobResults = append(state.PendingJobResults, PendingJobResult{ID: id,
		Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
}

// flushJobResults envia os resultados guardados, na ordem. O servidor fora interrompe o
// envio (os que faltam ficam para o próximo ciclo); uma recusa do servidor descarta o
// resultado, que nunca vai passar.
func (a *Agent) flushJobResults(ctx context.Context, state *State) outcome {
	for len(state.PendingJobResults) > 0 {
		p := state.PendingJobResults[0]
		r, err := a.Client.SendJobResult(ctx, p.ID, p.Result)
		out := a.classify(err, fmt.Sprintf("resultado do job %d", p.ID))
		if out == outcomeTransient || out == outcomeUnauthorized {
			return out
		}
		if out == outcomeOK {
			a.Logger.Info("resultado do job enviado", "job_id", p.ID, "status", p.Result.Status, "server", r.Status)
		}
		state.PendingJobResults = state.PendingJobResults[1:]
	}
	return outcomeOK
}

// Tolerância entre o reinício marcado e a volta da máquina (desligar, POST, boot) antes de
// o agente concluir que o reinício não aconteceu.
const rebootLate = 20 * time.Minute

// rebootLateInto: a do reinício que escolhe por onde iniciar, ou para na BIOS. É curta porque o recado dele fica na placa enquanto o agente espera. O aviso
// desse reinício já fecha os programas: cinco minutos depois da hora, com o computador ainda de pé, alguém cancelou.
const rebootLateInto = 5 * time.Minute

// scheduleReboots agenda o reinício pedido (Aula 8.6), depois das instalações do ciclo.
// Recusa sem tocar na máquina: sistema sem reinício pelo patchd, nenhum reinício pendente
// (ou não dá para saber), sem a hora do boot (o agente não conseguiria conferir), ou já
// há outro agendado. O resultado só vai depois que a máquina voltar (resolveReboot).
func (a *Agent) scheduleReboots(ctx context.Context, state *State, reboots []acceptedReboot) {
	for _, r := range reboots {
		reject := func(why string) {
			a.Logger.Warn("job recusado", "job_id", r.id, "reason", why)
			a.queueJobResult(state, r.id, protocol.JobResultRejected, why)
		}
		restart := a.Restart
		if r.into != "" && a.RestartInto != nil {
			restart = func(ctx context.Context, id int64, delay time.Duration) error {
				return a.RestartInto(ctx, id, delay, r.into)
			}
		} else if r.asked && a.RestartAsked != nil {
			restart = func(ctx context.Context, id int64, delay time.Duration) error {
				return a.RestartAsked(ctx, id, delay, r.force)
			}
		}
		switch {
		case r.into != "" && a.RestartInto == nil:
			reject("este computador não sabe escolher por onde iniciar nem parar na tela da BIOS")
			continue
		case r.into == "" && r.asked && a.RestartAsked == nil:
			reject("este sistema só reinicia pelo patchd quando há um reinício pendente")
			continue
		case restart == nil && a.RestartAsked != nil:
			reject("neste sistema não dá para saber se há reinício pendente: peça o reinício na página da máquina")
			continue
		case restart == nil || a.RebootStatus == nil:
			reject("este sistema não reinicia pelo patchd (só macOS, Linux e Windows)")
			continue
		}
		// Já há um reinício agendado (Aula 17.6: o usuário escolhe a hora, e a TI pode pedir
		// outro). Vale o mais cedo: o mais tarde fica atendido por ele e volta dispensado.
		var replaced *PendingReboot
		if pr := state.PendingReboot; pr != nil {
			if !a.now().UTC().Add(r.delay).Before(pr.At) {
				reject(jobs.RebootAlreadyScheduled)
				continue
			}
			if a.AbortRestart == nil {
				reject(fmt.Sprintf("já há um reinício agendado (job %d)", pr.JobID))
				continue
			}
			replaced = pr
		}
		st, err := a.RebootStatus(ctx)
		switch {
		case err != nil:
			reject("não foi possível verificar o reinício pendente: " + err.Error())
			continue
		case r.asked: // não depende do sinal
		case st.Pending == nil:
			reject("não dá para saber se há reinício pendente nesta máquina (" + strings.TrimSpace(st.Note) + ")")
			continue
		case !*st.Pending:
			reject(jobs.RebootNothingPending)
			continue
		}
		if st.LastBoot == nil {
			reject("sem a hora do último boot, o agente não conseguiria conferir o reinício")
			continue
		}
		if replaced != nil {
			if err := a.AbortRestart(ctx); err != nil {
				a.Logger.Error("reinício anterior não cancelado; o novo fica de fora", "job_id", r.id, "anterior", replaced.JobID, "error", err)
				a.queueJobResult(state, r.id, protocol.JobResultFailed, fmt.Sprintf("não foi possível trocar o reinício do job %d por este, mais cedo: %v", replaced.JobID, err))
				continue
			}
			a.Logger.Info("reinício anterior cancelado: o novo é mais cedo", "job_id", r.id, "anterior", replaced.JobID)
			a.stayOut(ctx, replaced)
			a.queueJobResult(state, replaced.JobID, protocol.JobResultRejected, jobs.RebootAlreadyScheduled)
			state.PendingReboot = nil
		}
		if err := restart(ctx, r.id, r.delay); errors.Is(err, jobs.ErrRefused) {
			reject(strings.TrimPrefix(err.Error(), jobs.ErrRefused.Error()+": "))
			continue
		} else if err != nil {
			a.Logger.Error("reinício não agendado", "job_id", r.id, "error", err)
			a.queueJobResult(state, r.id, protocol.JobResultFailed, "não foi possível agendar o reinício: "+err.Error())
			continue
		}
		state.PendingReboot = &PendingReboot{JobID: r.id, BootBefore: st.LastBoot.UTC(), At: a.now().UTC().Add(r.delay), Quiet: r.quiet, Into: r.into}
		a.watchReboot(state.PendingReboot)
		a.Logger.Warn("reinício agendado", "job_id", r.id, "at", state.PendingReboot.At.Format(time.RFC3339), "delay", r.delay.String())
	}
}

// resolveReboot confere, a cada ciclo, o reinício agendado: a máquina voltou (boot mais
// novo que o de antes) → a busca deste ciclo é forçada e o resultado "ok" vai depois dela;
// passou da hora com folga e não reiniciou (alguém cancelou com shutdown -c) → "falhou".
// Devolve o job a responder depois da busca (0: nenhum).
func (a *Agent) resolveReboot(ctx context.Context, state *State) int64 {
	pr := state.PendingReboot
	if pr == nil || a.RebootStatus == nil {
		return 0
	}
	if a.quietAborted(pr.JobID) {
		a.queueJobResult(state, pr.JobID, protocol.JobResultPostponed, jobs.ErrBusy.Error()+" na hora do reinício, que foi cancelado; vai de novo quando terminar")
		state.PendingReboot = nil
		return 0
	}
	if a.RestartHeld != nil {
		if why := a.RestartHeld(); why != "" {
			a.queueJobResult(state, pr.JobID, protocol.JobResultPostponed, why)
			state.PendingReboot = nil
			return 0
		}
	}
	st, err := a.RebootStatus(ctx)
	if err == nil && st.LastBoot != nil && st.LastBoot.After(pr.BootBefore.Add(time.Minute)) {
		a.Logger.Info("máquina reiniciada pelo job", "job_id", pr.JobID, "boot", st.LastBoot.UTC().Format(time.RFC3339))
		state.PendingReboot = nil
		return pr.JobID
	}
	late := rebootLate
	if pr.Into != "" {
		late = rebootLateInto
	}
	if a.now().After(pr.At.Add(late)) {
		why := fmt.Sprintf("o reinício marcado para %s UTC não aconteceu (cancelado na máquina com shutdown -c?)", pr.At.Format("2006-01-02 15:04"))
		a.Logger.Error("reinício não aconteceu", "job_id", pr.JobID)
		a.stayOut(ctx, pr)
		a.queueJobResult(state, pr.JobID, protocol.JobResultFailed, why)
		state.PendingReboot = nil
	}
	return 0
}

// stayOut desfaz o recado à placa de um reinício que não vai mais acontecer.
func (a *Agent) stayOut(ctx context.Context, pr *PendingReboot) {
	if pr.Into == "" || a.StayOut == nil {
		return
	}
	if err := a.StayOut(ctx, pr.Into); err != nil {
		a.Logger.Warn("o reinício foi cancelado, mas o próximo ainda pode parar na tela da BIOS, ou iniciar por onde ele pedia", "job_id", pr.JobID, "error", err)
	}
}

// rebootSettled: o servidor ainda mostra um reinício pendente que já não é o de agora, porque alguém reiniciou o
// computador pelo menu do sistema, sem job. A busca do dia só contaria isso no dia seguinte: até lá o painel e a
// Central cobravam um reinício já feito. Vale também quando o computador reiniciou e a pendência continua: a busca
// nova diz ao servidor quando foi o início e o que ainda falta.
func (a *Agent) rebootSettled(ctx context.Context, state State) bool {
	if !state.RebootPending || a.RebootStatus == nil {
		return false
	}
	st, err := a.RebootStatus(ctx)
	if err != nil {
		a.Logger.Warn("não foi possível conferir se o reinício pendente já aconteceu", "error", err)
		return false
	}
	switch {
	case st.Pending != nil && !*st.Pending:
		a.Logger.Info("o reinício que estava pendente já não está: nova busca para contar ao servidor")
		return true
	case st.LastBoot != nil && st.LastBoot.After(state.LastScanAt):
		a.Logger.Info("o computador reiniciou depois da última busca: nova busca para contar ao servidor", "boot", st.LastBoot.UTC().Format(time.RFC3339))
		return true
	}
	return false
}

// moveServer tenta a troca de endereço (Aula 9.2). O resultado "ok" vai pelo endereço
// novo: se ele chega, o TLS foi conferido (CA do sistema ou do -ca-file), o servidor
// aceitou a credencial lá e conferiu o canal; só então o endereço é gravado. Qualquer
// falha (certificado, rede, credencial recusada) deixa o agente onde está, e o motivo vai
// como "falhou" pelo endereço atual. Não há nova tentativa sozinha: quem corrige pede de novo.
func (a *Agent) moveServer(ctx context.Context, state *State) {
	m := state.PendingServerMove
	nc := *a.Client
	nc.BaseURL = m.URL
	a.Logger.Info("troca de endereço: entregando o resultado pelo endereço novo", "job_id", m.JobID, "to", m.URL)
	_, err := nc.SendJobResult(ctx, m.JobID, protocol.JobResult{Status: protocol.JobResultOK,
		Detail: "resultado entregue pelo endereço novo; o agente passa a usar " + m.URL, FinishedAt: a.now().UTC()})
	if ctx.Err() != nil {
		return // encerramento: a troca fica para o próximo ciclo
	}
	state.PendingServerMove = nil
	if err != nil {
		why := "o endereço novo não aceitou o resultado; o agente continua em " + a.Client.BaseURL + ": " + err.Error()
		a.Logger.Error("troca de endereço falhou", "job_id", m.JobID, "to", m.URL, "error", err)
		a.queueJobResult(state, m.JobID, protocol.JobResultFailed, why)
		return
	}
	if err := a.SaveServerURL(m.URL); err != nil {
		// O servidor já deu a troca por concluída; sem a credencial gravada, o agente segue
		// no endereço antigo, que ainda funciona, e o painel mostra o canal HTTP.
		a.Logger.Error("troca de endereço: o servidor confirmou, mas a credencial não foi gravada; o agente continua no endereço atual",
			"job_id", m.JobID, "error", err)
		return
	}
	a.Logger.Info("endereço do servidor trocado", "job_id", m.JobID, "from", a.Client.BaseURL, "to", m.URL)
	a.clientMu.Lock() // o canal do autoatendimento (Aula 17.3) lê o endereço de outra goroutine
	a.Client.BaseURL = m.URL
	a.clientMu.Unlock()
}

// runQueries responde as perguntas ao parque (só leitura, rápidas).
func (a *Agent) runQueries(ctx context.Context, list []acceptedQuery) []PendingJobResult {
	var out []PendingJobResult
	for _, q := range list {
		ans := a.Query(ctx, q.p).Clip()
		raw, err := json.Marshal(ans)
		status := protocol.JobResultOK
		if err != nil {
			status, raw = protocol.JobResultFailed, []byte(err.Error())
		}
		a.Logger.Info("pergunta respondida", "job_id", q.id, "sensor", q.p.Sensor, "resposta", ans.Value, "itens", len(ans.Items))
		// Os itens (perguntas por usuário) vão ao lado do detalhe: não cabem nele.
		out = append(out, PendingJobResult{ID: q.id, Result: protocol.JobResult{Status: status, Detail: string(raw), FinishedAt: a.now().UTC(),
			Items: ans.Items}})
	}
	return out
}

// runMessages mostra os recados da TI, na ordem.
func (a *Agent) runMessages(ctx context.Context, list []acceptedMessage) []PendingJobResult {
	var out []PendingJobResult
	for _, m := range list {
		who, err := a.Message(ctx, m.p)
		status, detail := protocol.JobResultOK, "na tela de "+who
		if err != nil {
			status, detail = protocol.JobResultFailed, err.Error()
		}
		a.Logger.Info("recado na tela", "job_id", m.id, "status", status, "detail", detail)
		out = append(out, PendingJobResult{ID: m.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runIsolations isola a máquina da rede, ou a devolve, na ordem dos pedidos.
func (a *Agent) runIsolations(ctx context.Context, list []acceptedIsolate) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		detail, err := a.Isolate(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
		}
		a.Logger.Warn("isolamento da rede", "job_id", j.id, "voltar", j.p.Release, "status", status, "detail", detail)
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
		a.IsolationChanged()
	}
	return out
}

// runLocalAdmin troca a senha do administrador de fábrica. O detalhe nunca traz a senha.
func (a *Agent) runLocalAdmin(ctx context.Context, list []acceptedLocalAdmin) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		detail, err := a.LocalAdmin(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
		}
		a.Logger.Info("senha do administrador local", "job_id", j.id, "guarda", j.p.Guard, "status", status, "detail", detail)
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runLocalAdminOn liga a conta de fábrica durante um atendimento.
func (a *Agent) runLocalAdminOn(ctx context.Context, list []acceptedLocalAdminOn) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		detail, err := a.LocalAdminOn(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
		}
		a.Logger.Warn("conta do administrador local", "job_id", j.id, "guarda", j.p.Guard, "status", status, "detail", detail)
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runTempAdmins dá ou tira o administrador por tempo limitado.
func (a *Agent) runTempAdmins(ctx context.Context, list []acceptedTempAdmin) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		detail, err := a.TempAdmin(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
		}
		a.Logger.Warn("administrador por tempo limitado", "job_id", j.id, "status", status, "detail", detail)
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runFileVaults cuida do FileVault. O detalhe nunca traz a chave.
func (a *Agent) runFileVaults(ctx context.Context, list []acceptedFileVault) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		detail, err := a.FileVault(ctx, j.id, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, err.Error()
		case err != nil:
			status, detail = protocol.JobResultFailed, err.Error()
		}
		a.Logger.Warn("FileVault", "job_id", j.id, "pedido", j.p.Action, "status", status, "detail", detail)
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// FileVaultChanged: o pedido do FileVault andou, e vai já no próximo check-in.
func (a *Agent) FileVaultChanged() { a.wakeFor(ReasonFileVault) }

// TempAdminChanged: alguém entrou ou saiu do grupo de administradores, e vai já no próximo check-in.
func (a *Agent) TempAdminChanged() { a.wakeFor(ReasonTempAdmin) }

// SupportChanged: alguém mexeu na conta de suporte, ou ela voltou ao normal, e vai já no próximo check-in.
func (a *Agent) SupportChanged() { a.wakeFor(ReasonSupport) }

// IsolationChanged: a situação do isolamento mudou, e vai já no próximo check-in.
func (a *Agent) IsolationChanged() { a.wakeFor(ReasonIsolation) }

// MacUpdateChanged: a atualização encomendada mudou de fase; o servidor sabe já (docs/macos.md).
func (a *Agent) MacUpdateChanged() { a.wakeFor(ReasonMacUpdate) }

// runQuickFixes faz as correções rápidas, uma por vez.
func (a *Agent) runQuickFixes(ctx context.Context, list []acceptedQuickFix) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		start := a.now()
		detail, err := a.QuickFix(ctx, j.p)
		status := protocol.JobResultOK
		switch {
		case errors.Is(err, jobs.ErrRefused):
			status, detail = protocol.JobResultRejected, joinDetail(err.Error(), detail)
		case err != nil:
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
		}
		if q, ok := jobs.QuickFixByID(j.p.Fix); ok && q.Check != "" {
			a.wakeFor(ReasonSecurity)
		}
		a.Logger.Info("correção rápida", "job_id", j.id, "correcao", j.p.Fix, "status", status, "detail", detail,
			"duration", a.now().Sub(start).Round(time.Second).String())
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runDiagnoses faz o diagnóstico uma vez e responde a todos os pedidos do ciclo com ele.
func (a *Agent) runDiagnoses(ctx context.Context, ids []int64) []PendingJobResult {
	start := a.now()
	d := a.Diagnose(ctx).Clip()
	a.Logger.Info("diagnóstico da máquina", "jobs", len(ids), "erros", len(d.Errors), "duration", a.now().Sub(start).Round(time.Second).String())
	detail := "diagnóstico coletado"
	if len(d.Errors) > 0 {
		detail += fmt.Sprintf("; %d bloco(s) sem leitura", len(d.Errors))
	}
	out := make([]PendingJobResult, 0, len(ids))
	for _, id := range ids {
		out = append(out, PendingJobResult{ID: id, Result: protocol.JobResult{Status: protocol.JobResultOK, Detail: detail, FinishedAt: a.now().UTC(), Diagnosis: &d}})
	}
	return out
}

// runCleanups faz as limpezas de temporários, uma por vez.
func (a *Agent) runCleanups(ctx context.Context, list []acceptedCleanup) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		start := a.now()
		detail, err := a.Cleanup(ctx, j.p)
		status := protocol.JobResultOK
		if err != nil {
			status, detail = protocol.JobResultFailed, joinDetail(err.Error(), detail)
		}
		a.Logger.Info("limpeza de temporários", "job_id", j.id, "status", status, "detail", detail,
			"duration", a.now().Sub(start).Round(time.Second).String())
		out = append(out, PendingJobResult{ID: j.id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}})
	}
	return out
}

// runShutdowns desliga a máquina (Aula 22.3) só se ninguém estiver conectado, nem em sessão
// desconectada; com alguém, conta quem e não desliga. Um job basta: os outros do mesmo ciclo
// ficam com o mesmo resultado.
func (a *Agent) runShutdowns(ctx context.Context, ids []int64) []PendingJobResult {
	res := func(id int64, status, detail string) PendingJobResult {
		return PendingJobResult{ID: id, Result: protocol.JobResult{Status: status, Detail: detail, FinishedAt: a.now().UTC()}}
	}
	var out []PendingJobResult
	users, err := a.LoggedUsers(ctx)
	status, detail := protocol.JobResultOK, ""
	switch {
	case err != nil:
		status, detail = protocol.JobResultFailed, "não desligou: não deu para saber quem está conectado ("+err.Error()+")"
	case len(users) > 0:
		names := make([]string, len(users))
		for i, u := range users {
			names[i] = u.Account
		}
		detail = "não desligou: sessão aberta de " + strings.Join(names, ", ")
	default:
		if err := a.Shutdown(ctx, ids[0]); err != nil {
			status, detail = protocol.JobResultFailed, "não foi possível agendar o desligar: "+err.Error()
		} else {
			detail = fmt.Sprintf("desligando em %d min: ninguém conectado", int(jobs.ShutdownDelay/time.Minute))
		}
	}
	a.Logger.Warn("desligar", "jobs", fmt.Sprint(ids), "resultado", detail)
	for _, id := range ids {
		out = append(out, res(id, status, detail))
	}
	return out
}

// runCommands roda os comandos do terminal do administrador, um por vez. O resultado leva o
// código de saída e o fim da saída; o comando que passa do tempo volta como falha, com o que
// saiu até ali.
func (a *Agent) runCommands(ctx context.Context, list []acceptedCommand) []PendingJobResult {
	var out []PendingJobResult
	for _, c := range list {
		// O comando pedido pelo Telegram só roda com a permissão que o usuário deu nesta
		// máquina, ainda valendo (o servidor não basta: a pergunta foi feita aqui).
		if c.p.Consent != "" && !a.consentValid(c.p.Consent) {
			why := "sem a permissão do usuário desta máquina (não foi dada aqui, venceu ou o agente reiniciou): peça de novo"
			a.Logger.Warn("job recusado", "job_id", c.id, "reason", why)
			out = append(out, PendingJobResult{ID: c.id, Result: protocol.JobResult{Status: protocol.JobResultRejected, Detail: why, FinishedAt: a.now().UTC()}})
			continue
		}
		res, err := a.Command(ctx, c.p)
		r := protocol.JobResult{Status: protocol.JobResultOK, Output: res.Output, FinishedAt: a.now().UTC()}
		switch {
		case err != nil:
			r.Status, r.Detail = protocol.JobResultRejected, err.Error()
		case res.TimedOut:
			r.Status, r.Detail = protocol.JobResultFailed, fmt.Sprintf("passou do tempo máximo de %d s e foi encerrado", c.p.TimeoutSec)
		default:
			code := res.ExitCode
			r.ExitCode = &code
			r.Detail = fmt.Sprintf("código de saída %d em %s", res.ExitCode, res.Took)
		}
		if res.Truncated {
			r.Detail += "; saída cortada (ficou o fim)"
		}
		a.Logger.Warn("comando do terminal executado", "job_id", c.id, "resultado", r.Detail)
		out = append(out, PendingJobResult{ID: c.id, Result: r})
	}
	return out
}

// runTerminalAsks faz a pergunta de cada pedido de permissão do terminal. Com o sim, guarda a
// permissão até o prazo; o resultado diz quem respondeu.
func (a *Agent) runTerminalAsks(ctx context.Context, list []acceptedAsk) []PendingJobResult {
	var out []PendingJobResult
	for _, j := range list {
		r := protocol.JobResult{Status: protocol.JobResultOK, FinishedAt: a.now().UTC()}
		who, ok, err := a.TerminalAsk(ctx, j.p)
		switch {
		case err != nil:
			r.Status, r.Detail = protocol.JobResultFailed, "a pergunta não foi feita: "+err.Error()
		case !ok:
			r.Status, r.Detail = protocol.JobResultFailed, "não permitido por "+askWho(who)+" (recusou ou não respondeu)"
		case !j.p.Until.After(a.now()):
			r.Status, r.Detail = protocol.JobResultFailed, "permitido por "+askWho(who)+", mas o prazo já passou"
		default:
			a.consentMu.Lock()
			if a.consents == nil {
				a.consents = map[string]time.Time{}
			}
			for k, until := range a.consents { // as vencidas saem
				if !until.After(a.now()) {
					delete(a.consents, k)
				}
			}
			a.consents[j.p.Session] = j.p.Until
			a.consentMu.Unlock()
			r.Detail = "permitido por " + askWho(who) + " até " + j.p.Until.UTC().Format(time.RFC3339)
		}
		r.FinishedAt = a.now().UTC()
		a.Logger.Warn("pedido do suporte para rodar comandos", "job_id", j.id, "por", j.p.By, "resultado", r.Detail)
		out = append(out, PendingJobResult{ID: j.id, Result: r})
	}
	return out
}

// consentValid: a permissão foi dada nesta máquina e ainda vale.
func (a *Agent) consentValid(session string) bool {
	a.consentMu.Lock()
	defer a.consentMu.Unlock()
	until, ok := a.consents[session]
	return ok && until.After(a.now())
}

func askWho(who string) string {
	if strings.TrimSpace(who) == "" {
		return "quem está na máquina"
	}
	return who
}

// terminalAskRefusal: por que o pedido de permissão é recusado ("" = aceito).
func (a *Agent) terminalAskRefusal(p jobs.TerminalAskParams) string {
	if a.TerminalAsk == nil || a.Command == nil {
		return "este agente não pergunta ao usuário pelo terminal (só o do Windows, com o terminal ligado)"
	}
	if err := p.CheckWindow(a.now()); err != nil {
		return err.Error()
	}
	return ""
}
