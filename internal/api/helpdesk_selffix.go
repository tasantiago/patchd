package api

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
)

// "Tente resolver agora" (docs/resolver.md): quem usa o computador pede, na Central, uma das correções
// rápidas que o administrador liberou. É o mesmo job do atendimento, do mesmo catálogo fechado; o que muda é
// quem pede e a lista, que nasce vazia. Não depende dos pedidos de ajuda: quem tem um ITSM também libera.

// HelpFixesKey: as correções liberadas ("impressao,dns"); vazio: nenhuma.
const HelpFixesKey = "PATCHD_AJUDA_CORRECOES"

const (
	selfFixWindow = time.Hour
	selfFixMax    = 4                // por computador, em selfFixWindow
	selfFixAgain  = 10 * time.Minute // a mesma, depois de dar certo: repetir não muda nada
	selfFixTried  = 24 * time.Hour   // o que o pedido de ajuda conta que já foi tentado
)

// selfFixesOf: o que a Central oferece nesta máquina (liberado e que o agente faz).
func (a *api) selfFixesOf(ctx context.Context, id string) ([]helpdesk.SelfFix, error) {
	if a.params == nil {
		return nil, nil
	}
	list, err := helpdesk.ParseSelfFixes(a.params.Value(HelpFixesKey))
	if err != nil || len(list) == 0 { // valor inválido só pelo .env: vale como vazio (a tela confere)
		return nil, nil
	}
	can, err := a.quickFixesOf(ctx, id)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(list, func(f helpdesk.SelfFix) bool {
		return !slices.ContainsFunc(can, func(q jobs.QuickFix) bool { return q.ID == f.ID })
	}), nil
}

type selfFixJob struct {
	store.JobRow
	Fix helpdesk.SelfFix
}

// selfFixJobs: as correções que as pessoas pediram nesta máquina desde since, da mais nova para a
// mais antiga. account vazio: de qualquer pessoa.
func (a *api) selfFixJobs(ctx context.Context, id, account string, since time.Time) ([]selfFixJob, error) {
	js, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		return nil, err
	}
	var out []selfFixJob
	for _, j := range js {
		if j.Type != jobs.TypeQuickFix || j.CreatedAt.Before(since) || !strings.HasPrefix(j.CreatedBy, store.SelfServiceAuthorPrefix) ||
			account != "" && !strings.EqualFold(j.CreatedBy, selfservice.Author(account)) {
			continue
		}
		full, ok, err := a.store.JobForMachine(ctx, id, j.ID) // a lista não traz os parâmetros
		if err != nil {
			return nil, err
		}
		if f, known := helpdesk.SelfFixByID(jobQuickFix(full)); ok && known {
			out = append(out, selfFixJob{j, f})
		}
	}
	return out, nil
}

// selfFixCatalog: o que dá para tentar e a última que a pessoa pediu.
func (a *api) selfFixCatalog(ctx context.Context, id, account string) (fixes []protocol.SelfServiceFixOption, fixing *protocol.SelfServiceFixing, err error) {
	list, err := a.selfFixesOf(ctx, id)
	if err != nil || len(list) == 0 {
		return nil, nil, err
	}
	for _, f := range list {
		fixes = append(fixes, protocol.SelfServiceFixOption{ID: f.ID, Label: f.Label, Hint: f.Hint})
	}
	last, err := a.selfFixJobs(ctx, id, account, a.now().Add(-selfFixWindow))
	if err != nil || len(last) == 0 {
		return fixes, nil, err
	}
	j := last[0]
	v := protocol.SelfServiceFixing{JobID: j.ID, Label: j.Fix.Label, State: helpdesk.SelfFixState(j.State), At: j.CreatedAt}
	switch {
	case v.State == protocol.SelfFixDone:
		v.Text = j.Fix.Done
	case v.State == protocol.SelfFixFailed || j.NotAfter.Before(a.now()): // o motivo técnico fica com a TI
		v.State, v.Text = protocol.SelfFixFailed, "Não deu certo desta vez. "+a.askForHelp("a equipe de TI já vê o que você tentou.")
	}
	return fixes, &v, nil
}

// askForHelp: para onde ir quando a correção não basta. then: o que dizer com os pedidos do patchd ligados.
func (a *api) askForHelp(then string) string {
	if a.helpOn() {
		return "Peça ajuda aqui embaixo: " + then
	}
	return "Fale com a equipe de TI."
}

// selfServiceHelpFix: POST /api/v1/agent/selfservice/help/fix.
func (a *api) selfServiceHelpFix(w http.ResponseWriter, r *http.Request, id string) {
	var h protocol.SelfServiceHelpFix
	if !decodeJSON(w, r, &h) {
		return
	}
	if err := h.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_help", err.Error())
		return
	}
	ctx := r.Context()
	// Um por vez, da conferência à gravação, como no pedido de ajuda: o clique duplo não pede duas.
	a.helpNew.Lock()
	defer a.helpNew.Unlock()
	list, err := a.selfFixesOf(ctx, id)
	var done []selfFixJob
	if err == nil {
		done, err = a.selfFixJobs(ctx, id, "", a.now().Add(-selfFixWindow))
	}
	if err != nil {
		a.internalError(w, r, "ler as correções liberadas", err)
		return
	}
	i := slices.IndexFunc(list, func(f helpdesk.SelfFix) bool { return f.ID == h.Fix })
	if i < 0 {
		writeJSON(w, http.StatusOK, helpRefused("Isso não está disponível neste computador. "+a.askForHelp("a equipe de TI resolve.")))
		return
	}
	for _, j := range done {
		if j.Fix.ID == h.Fix && j.State == jobs.StateDone && j.FinishedAt != nil && a.now().Sub(*j.FinishedAt) < selfFixAgain {
			writeJSON(w, http.StatusOK, helpRefused("Isso acabou de ser feito neste computador, e repetir não muda nada. "+a.askForHelp("a equipe de TI vê o que foi tentado.")))
			return
		}
	}
	if len(done) >= selfFixMax {
		writeJSON(w, http.StatusOK, helpRefused("Você já tentou bastante. "+a.askForHelp("a equipe de TI vê o que foi tentado.")))
		return
	}
	rec, refusal, err := a.requestQuickFix(ctx, id, h.Fix, selfservice.Author(h.Account))
	if err != nil {
		a.internalError(w, r, "pedir a correção", err)
		return
	}
	if refusal != "" { // o texto técnico é para o log; aqui, o que fazer
		a.logger.Info("correção pedida pela pessoa: recusada", "machine_id", id, "correcao", h.Fix, "motivo", refusal, "request_id", RequestID(ctx))
		writeJSON(w, http.StatusOK, helpRefused("O computador já está trabalhando numa correção, ou não pode fazer esta agora. Espere um minuto e tente de novo."))
		return
	}
	a.logger.Info("job criado pela Central", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "correcao", h.Fix, "request_id", RequestID(ctx))
	a.auditAs(r, h.Account, "autoatendimento", "ajuda.corrigir", id, fmt.Sprintf("job %d · %s", rec.ID, quickFixLabel(h.Fix)))
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceFixAsked, JobID: rec.ID,
		Message: "O computador já está fazendo isso. Costuma levar menos de um minuto."})
}

// selfFixTriedText: o que as pessoas tentaram sozinhas antes do pedido, para quem atende.
func (a *api) selfFixTriedText(ctx context.Context, t helpdesk.Ticket) (string, error) {
	l, err := a.selfFixJobs(ctx, t.MachineID, "", t.CreatedAt.Add(-selfFixTried))
	if err != nil {
		return "", err
	}
	var out []string
	for _, j := range l {
		at := j.CreatedAt
		if j.FinishedAt != nil {
			at = *j.FinishedAt
		}
		out = append(out, fmt.Sprintf("%s: %s %s", quickFixLabel(j.Fix.ID), stateLabel(j.State), ago(a.now().Sub(at))))
	}
	return strings.Join(out[:min(len(out), 5)], "; "), nil
}

// selfFixNumbers: quantas correções as pessoas pediram no período, e quantas delas não viraram
// pedido de ajuda daquele computador nas 24 horas seguintes.
func (a *api) selfFixNumbers(ctx context.Context, since time.Time, tickets []helpdesk.Ticket) (asked, alone int, err error) {
	js, err := a.store.SelfServiceJobs(ctx, since, helpNumbersMax)
	if err != nil {
		return 0, 0, err
	}
	opened := map[string][]time.Time{}
	for _, t := range tickets {
		opened[t.MachineID] = append(opened[t.MachineID], t.CreatedAt)
	}
	for _, j := range js {
		if j.Type != jobs.TypeQuickFix {
			continue
		}
		asked++
		if j.State == jobs.StateDone && !slices.ContainsFunc(opened[j.MachineID], func(t time.Time) bool {
			return !t.Before(j.CreatedAt) && t.Sub(j.CreatedAt) < selfFixTried
		}) {
			alone++
		}
	}
	return asked, alone, nil
}
