package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
	"github.com/tasantiago/patchd/internal/texto"
)

// O recado na tela (docs/mensagem.md): a TI escreve, e a janela aparece para quem está no
// computador agora ("reinicie quando puder", "estou mexendo na impressora"). Só texto, com quem
// mandou, sem resposta. Pela aba Diagnóstico e pelo robô.

// messageTTL: o recado vale para agora: o computador desligado não o mostra horas depois.
const messageTTL = 15 * time.Minute

// canMessage: o agente mostra recados.
func (a *api) canMessage(ctx context.Context, id string) (bool, error) {
	if a.jobKey == nil {
		return false, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	return slices.Contains(caps, protocol.CapabilityMessage), err
}

// requestMessage cria o job. refusal: por que nada foi mandado.
func (a *api) requestMessage(ctx context.Context, id, by, text string) (rec jobs.Record, refusal string, err error) {
	ok, err := a.canMessage(ctx, id)
	switch {
	case err != nil:
		return rec, "", err
	case a.jobKey == nil:
		return rec, "o servidor está sem a chave de jobs", nil
	case !ok:
		return rec, "o agente desta máquina não mostra recados: atualize o agente (no Linux, instale também o zenity)", nil
	}
	p := jobs.MessageParams{Text: protocol.CleanText(text), By: by}
	if err := p.Validate(); err != nil {
		return rec, strings.TrimPrefix(err.Error(), "mensagem: "), nil
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return rec, "", err
	}
	rec, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeMessage, TTL: messageTTL, By: by, Params: raw}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, "a máquina foi aposentada ou não existe mais", nil
	}
	return rec, "", err
}

func messageAudit(job int64, text string) string {
	return fmt.Sprintf("job %d · %s", job, texto.Clip(strings.Join(strings.Fields(text), " "), 200))
}

// messageAction: POST /painel/maquinas/{id}/recado (texto).
func (a *api) messageAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	text := r.PostFormValue("texto")
	rec, refusal, err := a.requestMessage(r.Context(), id, s.Username, text)
	if err != nil {
		a.internalError(w, r, "mandar o recado", err)
		return
	}
	if refusal != "" {
		http.Redirect(w, r, machinePath(id)+"?aba=diagnostico&erro=recado&"+url.Values{"motivo": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "maquina.recado", id, messageAudit(rec.ID, text))
	http.Redirect(w, r, machinePath(id)+"?aba=tarefas&criado=1&job="+fmt.Sprint(rec.ID), http.StatusSeeOther)
}

// --- No robô do Telegram ---------------------------------------------------------------

const tgMessageAct = "recado" // o botão "Recado na tela" do /maquina

func (a *api) tgMessageExecute(ctx context.Context, l store.TelegramLink, act tgAction) string {
	rec, refusal, err := a.requestMessage(ctx, act.A, l.Username, act.Note)
	switch {
	case err != nil:
		a.logger.Error("Telegram: mandar o recado", "error", err, "machine_id", act.A)
		return "Erro ao criar o job; nada foi mandado, nada mudou. Tente no painel."
	case refusal != "":
		return "Nada foi mandado, nada mudou: " + refusal + "."
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", act.A, "type", rec.Type, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "maquina.recado", act.A, messageAudit(rec.ID, act.Note)+" · "+tgViaTelegram)
	return fmt.Sprintf("Recado mandado por %s: job %d. %s", l.Username, rec.ID,
		a.tgWatchJob(ctx, l, act.A, rec.ID, "Aviso aqui quando aparecer na tela."))
}

// tgActionButton: um botão que pede algo desta máquina.
func (a *api) tgActionButton(e equip, op, kind, text, label string) []telegram.Button {
	now := a.now()
	tok := a.tgStateNow().put(tgAction{Kind: kind, A: e.ID, Label: label + " " + machineTitle(e), Expires: now.Add(tgListTTL)}, now)
	return []telegram.Button{{Text: text, Data: op + tok}}
}
