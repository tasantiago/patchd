package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/bioslegacy"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
)

// JobStore é o que a API usa da fila de jobs: entrega e resultado (Aula 8.1), criação,
// lista e cancelamento pelo painel (Aula 8.2).
type JobStore interface {
	DeliverJobs(ctx context.Context, machineID string, now time.Time) ([]protocol.SignedJob, error)
	JobForMachine(ctx context.Context, machineID string, id int64) (store.JobRow, bool, error)
	FinishJob(ctx context.Context, id int64, state, detail string, at time.Time) (bool, error)
	ScanReceivedAt(ctx context.Context, machineID string) (*time.Time, error)
	jobs.Queue // NextJobID e CreateJob
	ExpireJobs(ctx context.Context, now time.Time) (int64, error)
	Jobs(ctx context.Context, machineID string, limit int) ([]store.JobRow, error)
	CancelJob(ctx context.Context, id int64, by string) (bool, error)
	// SelfServiceJobs: os pedidos do autoatendimento, para o painel (Aula 17.7).
	SelfServiceJobs(ctx context.Context, since time.Time, limit int) ([]store.JobRow, error)
	// OpenSelfServiceJob: a máquina tem um job do autoatendimento em andamento (o limite de
	// downloads deixa passar os arquivos dele).
	OpenSelfServiceJob(ctx context.Context, machineID string) (bool, error)
}

// jobResult recebe o resultado de um job da máquina autenticada. O que o agente diz não
// basta (RF-08): "ok" só vira "concluido" quando o efeito aparece no servidor. Para o
// rescan, o efeito é uma busca recebida depois da entrega do job.
func (a *api) jobResult(w http.ResponseWriter, r *http.Request, machineID string) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		writeError(w, http.StatusNotFound, "not_found", "job desconhecido")
		return
	}
	var res protocol.JobResult
	if !decodeJSON(w, r, &res) {
		return
	}
	if res.Status != protocol.JobResultOK && res.Status != protocol.JobResultFailed && res.Status != protocol.JobResultRejected &&
		res.Status != protocol.JobResultPostponed {
		writeError(w, http.StatusUnprocessableEntity, "invalid_status", "status deve ser ok, falhou, rejeitado ou adiado")
		return
	}
	res.Detail = texto.Clip(res.Detail, 2000) // Aula 20.3: o corte em bytes partia o "ç" e o banco recusava
	// O job tem de ser desta máquina: a credencial de uma não fecha o job de outra.
	job, found, err := a.store.JobForMachine(r.Context(), machineID, id)
	if err != nil {
		a.internalError(w, r, "ler job", err)
		return
	}
	if !found {
		writeError(w, http.StatusNotFound, "not_found", "job desconhecido")
		return
	}
	if jobs.Final(job.State) {
		// Resultado repetido (o agente não soube que o primeiro chegou) ou job já encerrado.
		writeJSON(w, http.StatusOK, protocol.SubmitResponse{Status: "unchanged", ServerTime: a.now()})
		return
	}

	state, detail := a.judge(r, job, res)
	if state == judgeAgain {
		a.internalError(w, r, "conferir o resultado do job", errors.New(detail))
		return
	}
	// Pergunta em lista: os itens entram antes de o job fechar (a tela não mostra "respondeu"
	// sem a resposta); se a gravação falhar, o agente manda o resultado de novo.
	if job.Type == jobs.TypeQuery && state == jobs.StateDone && len(res.Items) > 0 && listQuestion(job) {
		items, _ := protocol.ClipAnswerItems(res.Items)
		if err := a.store.SaveQuestionItems(r.Context(), id, machineID, items); err != nil {
			a.internalError(w, r, "gravar os itens da pergunta", err)
			return
		}
	}
	// Diagnóstico: o retrato entra antes de o job fechar, pelo mesmo motivo.
	if job.Type == jobs.TypeDiagnose && state == jobs.StateDone {
		if err := a.store.SaveDiagnosis(r.Context(), store.MachineDiagnosis{JobID: id, MachineID: machineID, By: job.CreatedBy,
			ReceivedAt: a.now(), Data: res.Diagnosis.Clip()}); err != nil {
			a.internalError(w, r, "gravar o diagnóstico", err)
			return
		}
	}
	if job.Type == jobs.TypeCommand { // o terminal do administrador: a saída vai para o registro, também antes
		if err := a.terminalJobFinished(r.Context(), job, res); err != nil {
			a.internalError(w, r, "gravar a saída do comando", err)
			return
		}
	}
	changed, err := a.store.FinishJob(r.Context(), id, state, detail, a.now())
	if err != nil {
		a.internalError(w, r, "gravar resultado do job", err)
		return
	}
	if changed {
		a.count(jobsOf, job.Type, state)
	}
	if job.Type == jobs.TypeTerminalAsk { // o terminal pelo Telegram: com o sim, a sessão abre
		a.terminalAskSettle(r.Context(), job, state, detail)
	}
	if changed {
		a.tgKickResults() // o robô manda o resultado já, sem esperar a passada de 1 minuto
	}
	if job.Type == jobs.TypeLocalAdmin { // docs/admin-local.md: a guarda segue o job
		if err := a.settleLocalAdmin(r.Context(), machineID); err != nil {
			a.logger.Error("senha do administrador local: guarda não fechada (o quadro fecha depois)", "job_id", id, "error", err)
		}
	}
	if job.Type == jobs.TypeFileVault && changed { // docs/filevault.md
		a.fileVaultJobFinished(r.Context(), job, state, detail)
	}
	if job.Type == jobs.TypeTempAdmin && changed { // docs/admin-temporario.md
		a.tempAdminJobFinished(r.Context(), job, state, detail)
	}
	if job.Type == jobs.TypeIsolate && changed { // docs/isolar.md: o que falhou não fica "esperando"
		a.isolationJobFinished(r.Context(), job, state, detail)
	}
	if job.Type == jobs.TypeWakeOnLAN { // Aula 22.2: o pedido de ligar anota quem mandou o pacote
		a.wakeJobFinished(r.Context(), job, state)
	}
	if job.Type == jobs.TypeBIOSPassword { // Aula 21.5: a guarda segue o job
		if err := a.settleBIOS(r.Context(), machineID); err != nil {
			a.logger.Error("senha da BIOS: guarda não fechada (o cartão fecha depois)", "job_id", id, "error", err)
		}
	}
	level := a.logger.Info
	if state != jobs.StateDone {
		level = a.logger.Warn
	}
	level("job encerrado", "job_id", id, "machine_id", machineID, "type", job.Type, "state", state, "detail", detail,
		"request_id", RequestID(r.Context()))
	status := "stored"
	if !changed {
		status = "unchanged"
	}
	writeJSON(w, http.StatusOK, protocol.SubmitResponse{Status: status, ServerTime: a.now()})
}

// listQuestion: o job é de uma pergunta em lista (só essas guardam itens).
func listQuestion(job store.JobRow) bool {
	var payload jobs.Job
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return false
	}
	p, err := jobs.ParseQueryParams(payload.Params)
	return err == nil && jobs.ListSensor(p.Sensor)
}

// judgeAgain: o banco falhou na conferência. O job não é encerrado (uma falha do servidor não é falha
// da máquina, e numa campanha pausaria a etapa): o servidor responde erro, e o agente, que guarda o
// resultado, manda de novo.
const judgeAgain = ""

// judge decide o estado final a partir do que o agente informou e do efeito conferido.
func (a *api) judge(r *http.Request, job store.JobRow, res protocol.JobResult) (string, string) {
	switch {
	case res.Status == protocol.JobResultRejected && job.Type == jobs.TypeReboot && res.Detail == jobs.RebootNothingPending:
		// Aula 16.5: a máquina já não tinha reinício pendente (reiniciou por conta própria,
		// ou a busca da liberação estava velha). Nada a fazer não é falha: numa campanha, uma
		// recusa pausaria a etapa por uma máquina que está em dia.
		return jobs.StateDismissed, "dispensado: a máquina já não tinha reinício pendente (o agente conferiu na hora)"
	case res.Status == protocol.JobResultRejected && job.Type == jobs.TypeReboot && res.Detail == jobs.RebootAlreadyScheduled:
		// Aula 17.6: dois reinícios (o do usuário e o da TI, por exemplo): vale o mais cedo, e
		// o outro está atendido por ele.
		return jobs.StateDismissed, "dispensado: já havia um reinício agendado para antes (o agente conferiu na hora)"
	}
	switch res.Status {
	case protocol.JobResultRejected:
		return jobs.StateRejected, "recusado pelo agente: " + strings.TrimPrefix(res.Detail, jobs.ErrRefused.Error()+": ")
	case protocol.JobResultFailed:
		return jobs.StateFailed, "o agente informou falha: " + res.Detail
	case protocol.JobResultPostponed:
		return jobs.StatePostponed, "adiado pelo agente: " + strings.TrimPrefix(res.Detail, jobs.ErrRetry.Error()+": ")
	}
	if job.Type == jobs.TypeServerURL {
		return a.judgeServerURL(r, job)
	}
	if job.Type == jobs.TypeThirdParty {
		return a.judgeThirdParty(r, job, res)
	}
	if job.Type == jobs.TypeUninstall {
		return a.judgeUninstall(r, job, res)
	}
	if job.Type == jobs.TypeInstall { // docs/linux.md
		return a.judgeInstall(r, job, res)
	}
	if job.Type == jobs.TypeBIOSPassword { // Aula 21.5
		return a.judgeBIOS(r, job, res)
	}
	if job.Type == jobs.TypeBIOSSettings { // docs/bios-config.md
		return a.judgeBIOSSettings(r, job, res)
	}
	if job.Type == jobs.TypeBIOSBoot { // docs/bios-inicializacao.md
		return bootJudgeJob(res)
	}
	if job.Type == jobs.TypeCommand {
		// O comando do terminal: rodou; o código de saída e a saída ficam no registro do terminal.
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeScript {
		// O pacote de scripts: terminou com o código zero. Se instalou o que devia, quem diz é o inventário (docs/pacotes-de-scripts.md).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeMessage || job.Type == jobs.TypeScreen || job.Type == jobs.TypeNeighbors {
		// O recado apareceu, a tela remota abriu, a rede foi varrida: só o agente vê.
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeTerminalAsk {
		// O pedido do terminal pelo Telegram: o agente diz quem permitiu (terminalAskSettle).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeShutdown {
		// O desligar: o agente conta se desligou ou por que não (alguém conectado).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeDiagnose {
		// O diagnóstico: o efeito é o retrato que veio junto (gravado pelo jobResult).
		if res.Diagnosis == nil || res.Diagnosis.Check() != nil {
			return jobs.StateFailed, "o agente respondeu sem o diagnóstico"
		}
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeLocalAdmin {
		// A senha do administrador local: o Windows aceitou a troca (a chamada não tem meio-termo).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeLocalAdminOn {
		// A conta de fábrica ligada: o agente confere no Windows que ela ligou.
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeFileVault {
		// O FileVault: o agente confere no macOS. A chave vem à parte (submitDiskKey).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeTempAdmin {
		// O administrador por tempo limitado: o Windows aceitou a mudança do grupo.
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeIsolate {
		// O isolamento: o agente só responde sucesso depois de alcançar o servidor já isolado.
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeQuickFix {
		// A correção rápida: o agente confere o efeito na máquina (o serviço de pé, a fila vazia).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeMacUpdate {
		// A encomenda da atualização do macOS (docs/macos.md): o Mac a aceitou. O andamento vem no estado, e o
		// efeito, na versão instalada (a avaliação do parque).
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeCleanup {
		// A limpeza: o efeito é o espaço liberado, que o agente mede e conta no detalhe.
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeQuery {
		// Perguntas ao parque: a resposta é o efeito (só leitura); o detalhe guarda o JSON.
		if bioslegacy.Mentions(res.Detail) {
			// O agente anterior à correção responde a pergunta "programa" com a senha da BIOS
			// do marcador do .bat ao lado do nome (docs/bios-senha.md, seção 11). Não entra no banco.
			held, _ := json.Marshal(jobs.QueryAnswer{Value: "resposta retida", Extra: "a resposta citava o marcador " + bioslegacy.KeyName +
				", que guarda a senha da BIOS; atualize o agente desta máquina e pergunte de novo"})
			return jobs.StateDone, string(held)
		}
		return jobs.StateDone, res.Detail
	}
	if job.Type == jobs.TypeWakeOnLAN {
		// docs/wake-on-lan.md, Aula 22.2: o job é do repetidor, e o efeito dele é o pacote na
		// rede, que só o repetidor vê. Se a máquina acordou, conta o pedido (o check-in dela).
		return jobs.StateDone, "pacote enviado: " + res.Detail
	}
	// Os outros tipos exigem uma busca recebida depois da entrega: é nela que o efeito aparece.
	at, err := a.store.ScanReceivedAt(r.Context(), job.MachineID)
	if err != nil {
		return judgeAgain, "ler a hora da busca: " + err.Error()
	}
	if at == nil || job.DeliveredAt == nil || at.Before(*job.DeliveredAt) {
		return jobs.StateFailed, "o agente informou sucesso, mas nenhuma busca nova chegou depois da entrega"
	}
	when := at.UTC().Format("2006-01-02 15:04:05")
	switch job.Type {
	case jobs.TypeRescan:
		return jobs.StateDone, fmt.Sprintf("busca nova recebida em %s UTC", when)
	case jobs.TypeUpdate:
		return a.judgeUpdate(r, job, when)
	case jobs.TypeReboot:
		return a.judgeReboot(r, job, when)
	case jobs.TypeWinUpdate:
		return a.judgeWinUpdate(r, job, res, when)
	}
	return jobs.StateFailed, "tipo de job sem conferência no servidor: " + job.Type
}

// judgeUpdate confere, na busca nova, que nenhum pacote pedido continua abaixo da versão
// pedida (Aula 8.4). No apt, o item pendente traz a versão instalada; no dnf, um advisory
// pendente com correção até a versão pedida mostra que ela não foi instalada.
func (a *api) judgeUpdate(r *http.Request, job store.JobRow, when string) (string, string) {
	var payload jobs.Job
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return jobs.StateFailed, "o servidor não conseguiu ler os pacotes do job"
	}
	params, err := jobs.ParseUpdateParams(payload.Params)
	if err != nil {
		return jobs.StateFailed, "pacotes do job ilegíveis: " + err.Error()
	}
	rep, found, err := a.store.LatestScan(r.Context(), job.MachineID)
	if err != nil {
		return judgeAgain, "ler a busca nova: " + err.Error()
	}
	if !found {
		return jobs.StateFailed, "o servidor não conseguiu ler a busca nova"
	}
	still := stillPending(params.Packages, rep)
	if len(still) > 0 {
		return jobs.StateFailed, fmt.Sprintf("a busca de %s UTC ainda mostra pendente: %s", when, strings.Join(still, "; "))
	}
	return jobs.StateDone, fmt.Sprintf("%d pacote(s) conferidos na busca de %s UTC: %s", len(params.Packages), when, strings.Join(params.Names(), ", "))
}

// judgeWinUpdate confere, na busca nova, as atualizações do job windows_update (Aula 16.1).
// Sumiram da busca da fonte da política: concluído. Continuam lá com reinício pendente: o
// Windows só as dá por instaladas depois do boot; concluído, com o aviso. Continuam lá sem
// reinício pendente: o "ok" do agente não se confirma.
func (a *api) judgeWinUpdate(r *http.Request, job store.JobRow, res protocol.JobResult, when string) (string, string) {
	var payload jobs.Job
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return jobs.StateFailed, "o servidor não conseguiu ler as atualizações do job"
	}
	params, err := jobs.ParseWinUpdateParams(payload.Params)
	if err != nil {
		return jobs.StateFailed, "atualizações do job ilegíveis: " + err.Error()
	}
	rep, found, err := a.store.LatestScan(r.Context(), job.MachineID)
	if err != nil {
		return judgeAgain, "ler a busca nova: " + err.Error()
	}
	if !found {
		return jobs.StateFailed, "o servidor não conseguiu ler a busca nova"
	}
	agent := "agente: " + res.Detail
	if (params.Source == jobs.WinSourceMicrosoft || params.Fallback) && !strings.Contains(res.Detail, "Microsoft Update") {
		agent = "fonte " + params.SourceLabel() + "; " + agent
	}
	still, failed := jobs.StillMissing(params, rep)
	switch {
	case failed != "":
		return jobs.StateFailed, fmt.Sprintf("%s na busca de %s UTC; %s", failed, when, agent)
	case len(still) == 0:
		return jobs.StateDone, fmt.Sprintf("a busca de %s UTC não mostra mais %s; %s", when, strings.Join(params.Labels(), ", "), agent)
	case rep.Reboot != nil && rep.Reboot.Pending != nil && *rep.Reboot.Pending:
		return jobs.StateDone, fmt.Sprintf("instalada(s), aguardando reinício: a busca de %s UTC ainda mostra %s e há reinício pendente; %s",
			when, strings.Join(still, ", "), agent)
	}
	return jobs.StateFailed, fmt.Sprintf("a busca de %s UTC ainda mostra pendente: %s, sem reinício pendente; %s", when, strings.Join(still, ", "), agent)
}

// judgeReboot confere o reinício na busca nova (Aula 8.6): o último boot é posterior à
// entrega do job, e a busca não mostra mais reinício pendente.
func (a *api) judgeReboot(r *http.Request, job store.JobRow, when string) (string, string) {
	rep, found, err := a.store.LatestScan(r.Context(), job.MachineID)
	if err != nil {
		return judgeAgain, "ler a busca nova: " + err.Error()
	}
	if !found {
		return jobs.StateFailed, "o servidor não conseguiu ler a busca nova"
	}
	rb := rep.Reboot
	switch {
	case rb == nil || rb.LastBoot == nil:
		return jobs.StateFailed, fmt.Sprintf("a busca de %s UTC não informa a hora do boot", when)
	case !rb.LastBoot.After(*job.DeliveredAt):
		return jobs.StateFailed, fmt.Sprintf("o último boot (%s UTC) é anterior à entrega do job: a máquina não reiniciou", rb.LastBoot.UTC().Format("2006-01-02 15:04"))
	case rb.Pending != nil && *rb.Pending:
		return jobs.StateFailed, fmt.Sprintf("reiniciou às %s UTC, mas a busca de %s UTC ainda mostra reinício pendente", rb.LastBoot.UTC().Format("15:04"), when)
	}
	if rb.Pending == nil { // o macOS não diz se há um pendente
		return jobs.StateDone, fmt.Sprintf("reiniciou às %s UTC", rb.LastBoot.UTC().Format("2006-01-02 15:04"))
	}
	return jobs.StateDone, fmt.Sprintf("reiniciou às %s UTC; a busca de %s UTC não mostra reinício pendente", rb.LastBoot.UTC().Format("2006-01-02 15:04"), when)
}

// judgeServerURL confere a troca de endereço (Aula 9.2). O efeito é o próprio resultado:
// o agente só o envia pelo endereço novo, então ele tem de chegar por TLS e no host pedido.
// Um "ok" que chega por HTTP, ou por outro endereço, não prova a troca.
func (a *api) judgeServerURL(r *http.Request, job store.JobRow) (string, string) {
	var payload jobs.Job
	if err := json.Unmarshal([]byte(job.Payload), &payload); err != nil {
		return jobs.StateFailed, "o servidor não conseguiu ler o endereço do job"
	}
	p, err := jobs.ParseServerURLParams(payload.Params)
	if err != nil {
		return jobs.StateFailed, "endereço do job ilegível: " + err.Error()
	}
	host := strings.TrimPrefix(p.URL, "https://")
	switch {
	case r.TLS == nil:
		return jobs.StateFailed, "o agente informou a troca, mas o resultado chegou sem TLS: a troca não aconteceu"
	case !strings.EqualFold(r.Host, host):
		return jobs.StateFailed, fmt.Sprintf("o resultado chegou por TLS em %s, não no endereço pedido (%s)", r.Host, p.URL)
	}
	return jobs.StateDone, fmt.Sprintf("resultado recebido por HTTPS em %s: a máquina passou a usar o endereço novo", p.URL)
}

// stillPending lista os pacotes pedidos que a busca ainda mostra abaixo da versão pedida.
// Uma fonte que falhou na busca não prova nada: o pacote conta como pendente.
func stillPending(pkgs []jobs.Package, rep protocol.PatchScanReport) []string {
	var out []string
	for _, p := range pkgs {
		problem := ""
		for _, s := range rep.Scans {
			if s.Source != "apt" && s.Source != "dnf" && s.Source != "zypper" {
				continue
			}
			if s.Missing == nil {
				problem = "a busca do " + s.Source + " falhou (" + s.Error + ")"
				break
			}
			for _, u := range s.Missing {
				if u.Package != p.Name {
					continue
				}
				if s.Source == "apt" {
					if c, err := version.CompareDpkg(u.InstalledVersion, p.MinVersion); u.InstalledVersion == "" || err != nil || c < 0 {
						problem = fmt.Sprintf("%s instalada %s, pedida ≥ %s", p.Name, dashIfEmpty(u.InstalledVersion), p.MinVersion)
					}
				} else if c, err := version.CompareRPM(u.FixedVersion, p.MinVersion); err != nil || c <= 0 {
					problem = fmt.Sprintf("%s com %s pendente (correção %s, pedida ≥ %s)", p.Name, u.ID, u.FixedVersion, p.MinVersion)
				}
			}
		}
		if problem != "" {
			out = append(out, problem)
		}
	}
	return out
}

func dashIfEmpty(s string) string {
	if s == "" {
		return "?"
	}
	return s
}
