package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O resultado no privado: cada job pedido pelo robô (busca, instalação, correção, reinício,
// pedido do autoatendimento aprovado) fica guardado (migração 0102) e, quando chega a um
// estado final, o robô manda o resultado na conversa privada de quem pediu. Vínculo vencido
// ou desfeito: nada vai, e a linha some.

// tgResultsEvery: de quanto em quanto tempo o robô confere os jobs (var: os testes zeram).
var tgResultsEvery = time.Minute

const (
	tgResultsBatch = 50
	// tgWatchMaxAge: um job vence em até jobs.MaxTTL; passado isso com folga, a espera é lixo.
	tgWatchMaxAge = jobs.MaxTTL + 24*time.Hour
	tgDetailMax   = 600
)

// tgWatchJob guarda o job pedido pelo robô para avisar o resultado. Falhar aqui não desfaz o
// job: só não haverá o aviso, e a frase devolvida diz isso em vez da promessa.
func (a *api) tgWatchJob(ctx context.Context, l store.TelegramLink, machineID string, jobID int64, promise string) string {
	if l.TelegramID == 0 {
		return tgNoWatch
	}
	if err := a.store.WatchTelegramJob(ctx, store.TelegramJobWatch{JobID: jobID, MachineID: machineID, TelegramID: l.TelegramID, CreatedAt: a.now()}); err != nil {
		a.logger.Warn("Telegram: guardar o job para avisar o resultado", "error", err, "job_id", jobID)
		return tgNoWatch
	}
	return promise
}

// tgNoWatch: no lugar da promessa de avisar, quando ela não ficou guardada.
const tgNoWatch = "Não deu para guardar o aviso: acompanhe na página da máquina, no painel."

// tgJobResults: uma passada pelos jobs esperando. Erro do banco ou do Telegram (fora uma
// recusa definitiva da conversa) devolve o erro e deixa a linha para a próxima passada.
func (a *api) tgJobResults(ctx context.Context, c *telegram.Client) error {
	ws, err := a.store.TelegramJobWatches(ctx, tgResultsBatch)
	if err != nil {
		return err
	}
	now, held := a.now(), &a.tgStateNow().held
	for _, w := range ws {
		key := fmt.Sprintf("job:%d", w.JobID)
		if held.Has(key) { // já saiu; faltou apagar o pedido
			if err := a.store.DeleteTelegramJobWatch(ctx, w.JobID); err != nil {
				return err
			}
			held.Forget(key)
			continue
		}
		j, ok, err := a.store.JobForMachine(ctx, w.MachineID, w.JobID)
		if err != nil {
			return err
		}
		if ok && !jobs.Final(j.State) {
			if now.Sub(w.CreatedAt) <= tgWatchMaxAge {
				continue
			}
			ok = false
		}
		var text telegram.HTML
		var kb telegram.Keyboard
		if ok {
			var ready bool
			if text, kb, ready, err = a.tgJobResultText(ctx, j); err != nil {
				return err
			}
			if !ready && now.Sub(w.CreatedAt) <= tgWatchMaxAge {
				continue // o resultado ainda está sendo gravado (a saída do terminal): a próxima passada manda
			}
		}
		if ok && text != "" {
			// A conta de agora: quem perdeu o perfil não recebe nem o que tinha pedido, e o terminal é só do admin.
			l, refusal, err := a.tgAccount(ctx, w.TelegramID)
			if err != nil {
				return err
			}
			shell := j.Type == jobs.TypeTerminalAsk || j.Type == jobs.TypeCommand
			if refusal == "" && (!shell || l.Role == panel.RoleAdmin) {
				_, err := c.SendMessage(ctx, fmt.Sprint(w.TelegramID), text, kb)
				var api *telegram.APIError
				switch {
				case err != nil && errors.As(err, &api) && (api.Code == 400 || api.Code == 403):
					// A conversa não existe mais ou o usuário bloqueou o robô: não há a quem mandar.
					a.logger.Warn("Telegram: resultado do job sem destino", "error", err, "job_id", j.ID)
				case err != nil:
					return err
				}
			}
		}
		if err := a.store.DeleteTelegramJobWatch(ctx, w.JobID); err != nil {
			held.Remember(key, now)
			return err
		}
	}
	return nil
}

// tgJobResultText: o resultado do job, em poucas linhas. ready falso: ainda não dá para
// dizer (a saída do terminal não foi gravada); text vazio e ready: nada a mandar.
func (a *api) tgJobResultText(ctx context.Context, j store.JobRow) (text telegram.HTML, kb telegram.Keyboard, ready bool, err error) {
	title := j.MachineID
	if r := []rune(title); len(r) > 8 {
		title = string(r[:8])
	}
	if e, ok, err := a.tgMachine(ctx, j.MachineID); err == nil && ok {
		title = machineTitle(e)
	}
	if j.Type == jobs.TypeTerminalAsk || j.Type == jobs.TypeCommand {
		text, ready, err = a.tgTermResultText(ctx, j, title)
		return text, nil, ready, err
	}
	if j.Type == jobs.TypeDiagnose && j.State == jobs.StateDone {
		if h, kb, ok, err := a.tgDiagnosisText(ctx, j, title); err != nil || ok {
			return h, kb, true, err
		}
	}
	mark := "✅"
	switch j.State {
	case jobs.StateFailed, jobs.StateRejected:
		mark = "❌"
	case jobs.StateExpired, jobs.StateCanceled, jobs.StatePostponed, jobs.StateDismissed:
		mark = "⚠️"
	}
	what := typeLabel(j.Type)
	if j.Type == jobs.TypeQuickFix {
		if fix := jobQuickFix(j); fix != "" {
			what += ": " + quickFixLabel(fix)
		}
	}
	h := telegram.Fmt("%s <b>Job %d · %s</b>\n🖥 %s: <b>%s</b>", mark, j.ID, what, title, stateLabel(j.State))
	switch j.State {
	case jobs.StateExpired:
		h += "\n" + tgHint("A máquina não fez contato a tempo.")
	case jobs.StatePostponed:
		h += "\n" + tgHint("O agente vai tentar de novo (programa aberto ou outro instalador rodando).")
	}
	if d := strings.TrimSpace(j.Detail); d != "" {
		h += telegram.Fmt("\n<blockquote>%s</blockquote>", telegram.ClipTo(d, tgDetailMax))
	}
	if a.publicURL != "" {
		h += "\n🔗 " + telegram.Link(strings.TrimRight(a.publicURL, "/")+machinePath(j.MachineID)+"?aba=tarefas", "Ver no painel")
	}
	return h, nil, true, nil
}
