package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/telegram"
)

// Correções rápidas do atendimento (docs/correcoes-rapidas.md): o catálogo fechado de
// internal/jobs (QuickFixes), pedido pela aba Diagnóstico ou pelo robô. O job leva só o nome da
// correção; o que ela faz é fixo no agente.

// quickFixTTL: a correção vale para agora: a máquina desligada não a recebe horas depois.
const quickFixTTL = 30 * time.Minute

// quickFixesOf: as correções que a máquina aceita (o agente anuncia, o sistema tem).
func (a *api) quickFixesOf(ctx context.Context, id string) ([]jobs.QuickFix, error) {
	if a.jobKey == nil {
		return nil, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil || !slices.Contains(caps, protocol.CapabilityQuickFix) {
		return nil, err
	}
	family, _, err := a.store.MachinePlatform(ctx, id)
	list := jobs.QuickFixesFor(family)
	if !slices.Contains(caps, protocol.CapabilitySecurityFix) {
		list = supportFixes(list)
	}
	if !slices.Contains(caps, protocol.CapabilityLockScreen) {
		list = slices.DeleteFunc(slices.Clone(list), func(q jobs.QuickFix) bool { return q.ID == jobs.QuickFixLock })
	}
	if !slices.Contains(caps, protocol.CapabilityMacFixes) {
		list = slices.DeleteFunc(slices.Clone(list), func(q jobs.QuickFix) bool { return slices.Contains(jobs.MacFixes, q.ID) })
	}
	if !slices.Contains(caps, protocol.CapabilityLinuxFixes) {
		list = slices.DeleteFunc(slices.Clone(list), func(q jobs.QuickFix) bool { return slices.Contains(jobs.LinuxFixes, q.ID) })
	}
	return list, err
}

// supportFixes: só as do atendimento (as de segurança ficam na aba Segurança e no /seguranca).
func supportFixes(list []jobs.QuickFix) []jobs.QuickFix {
	return slices.DeleteFunc(slices.Clone(list), func(q jobs.QuickFix) bool { return q.Check != "" })
}

// requestQuickFix cria o job da correção. refusal: por que nada foi pedido.
func (a *api) requestQuickFix(ctx context.Context, id, fix, by string) (rec jobs.Record, refusal string, err error) {
	list, err := a.quickFixesOf(ctx, id)
	if err != nil {
		return rec, "", err
	}
	switch {
	case a.jobKey == nil:
		return rec, "o servidor está sem a chave de jobs", nil
	case len(list) == 0:
		return rec, "o agente desta máquina é anterior às correções rápidas: atualize o agente", nil
	case !slices.ContainsFunc(list, func(q jobs.QuickFix) bool { return q.ID == fix }):
		return rec, "esta correção não serve ao sistema da máquina", nil
	}
	open, err := a.openJob(ctx, id, jobs.TypeQuickFix)
	if err != nil {
		return rec, "", err
	}
	if open > 0 {
		return rec, fmt.Sprintf("já há uma correção em andamento nesta máquina (job %d): espere ela terminar", open), nil
	}
	raw, err := json.Marshal(jobs.QuickFixParams{Fix: fix})
	if err != nil {
		return rec, "", err
	}
	rec, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeQuickFix, TTL: quickFixTTL, By: by, Params: raw}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		return rec, "a máquina foi aposentada ou não existe mais", nil
	}
	return rec, "", err
}

// quickFixAction: POST /painel/maquinas/{id}/corrigir (correcao).
func (a *api) quickFixAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	fix := r.PostFormValue("correcao")
	tab := "diagnostico"
	if q, ok := jobs.QuickFixByID(fix); ok && q.Check != "" {
		tab = "seguranca"
		if s.Role != panel.RoleAdmin { // mudar a proteção do computador é decisão do administrador
			a.forbidden(w, r, s, "correção de segurança: "+q.ID)
			return
		}
	}
	back := machinePath(id) + "?aba=" + tab
	rec, refusal, err := a.requestQuickFix(r.Context(), id, fix, s.Username)
	ticket, _ := strconv.ParseInt(r.PostFormValue("pedido"), 10, 64) // veio da página de um pedido de ajuda
	if ticket > 0 && err == nil {
		if h, ok := a.helpFixDone(r, s, ticket, id, fix, rec.ID); ok {
			back = h
			if refusal != "" {
				http.Redirect(w, r, back+"?"+url.Values{"erro": {refusal}}.Encode(), http.StatusSeeOther)
				return
			}
		}
	}
	if err != nil {
		a.internalError(w, r, "pedir a correção rápida", err)
		return
	}
	if refusal != "" {
		http.Redirect(w, r, back+"&erro=correcao&"+url.Values{"motivo": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "correcao", fix, "username", s.Username,
		"request_id", RequestID(r.Context()))
	a.audit(r, s, "correcao.pedir", id, fmt.Sprintf("job %d · %s", rec.ID, quickFixLabel(fix)))
	http.Redirect(w, r, back, http.StatusSeeOther)
}

func quickFixLabel(id string) string {
	if q, ok := jobs.QuickFixByID(id); ok {
		return q.Label
	}
	return id
}

// jobQuickFix: a correção de um job, lida do que foi assinado.
func jobQuickFix(j store.JobRow) string {
	var payload jobs.Job
	if json.Unmarshal([]byte(j.Payload), &payload) != nil {
		return ""
	}
	p, err := jobs.ParseQuickFixParams(payload.Params)
	if err != nil {
		return ""
	}
	return p.Fix
}

type quickFixView struct {
	List    []jobs.QuickFix
	Labels  map[string]string // as que a máquina aceita, para o botão do achado
	Waiting string
	Last    string // o resultado da mais recente (última hora)
	Level   string
}

// quickFixView monta o quadro das correções. waiting: há uma em aberto (a página se recarrega).
// can: quem olha pode pedir. security: as da aba Segurança (só o admin); senão, as do atendimento.
func (a *api) quickFixView(ctx context.Context, id string, can, security bool, list []store.JobRow) (v quickFixView, waiting bool, err error) {
	if can {
		if v.List, err = a.quickFixesOf(ctx, id); err != nil {
			return v, false, err
		}
		v.List = slices.DeleteFunc(slices.Clone(v.List), func(q jobs.QuickFix) bool { return (q.Check != "") != security })
	}
	for _, j := range list { // da mais nova para a mais antiga
		if j.Type != jobs.TypeQuickFix {
			continue
		}
		full, _, err := a.store.JobForMachine(ctx, id, j.ID) // a lista não traz os parâmetros
		if err != nil {
			return v, false, err
		}
		fix, _ := jobs.QuickFixByID(jobQuickFix(full))
		if (fix.Check != "") != security && jobs.Final(j.State) {
			break // o resultado é o da outra aba
		}
		label := cmp.Or(fix.Label, "correção")
		switch {
		case !jobs.Final(j.State) && j.NotAfter.After(a.now()):
			v.Waiting = fmt.Sprintf("%s: pedido por %s %s (job %d)", label, j.CreatedBy, ago(a.now().Sub(j.CreatedAt)), j.ID)
			waiting = a.now().Sub(j.CreatedAt) < diagnosisRefreshFor
		case j.FinishedAt != nil && a.now().Sub(*j.FinishedAt) < time.Hour:
			v.Level = "ok"
			if j.State != jobs.StateDone {
				v.Level = "erro"
			}
			v.Last = fmt.Sprintf("%s %s: %s", label, ago(a.now().Sub(*j.FinishedAt)), stateLabel(j.State))
			if j.Detail != "" {
				v.Last += " · " + j.Detail
			}
		}
		break
	}
	v.Labels = map[string]string{}
	if v.Waiting == "" {
		for _, q := range v.List {
			v.Labels[q.ID] = q.Label
		}
	}
	return v, waiting, nil
}

func init() {
	template.Must(pages.New("correcoes-rapidas").Parse(`{{define "correcoes-rapidas"}}{{if or .V.Fixes.List .V.Fixes.Waiting .V.Fixes.Last}}
<div class="card" id="correcoes"><div class="card-cab"><h2>Correções rápidas</h2><span class="muted">de um catálogo fechado; a máquina faz na hora</span></div>
{{if .V.Fixes.Waiting}}<p class="aviso ok" role="status">{{.V.Fixes.Waiting}}. Esperando a máquina.</p>{{end}}
{{if .V.Fixes.Last}}<p class="aviso {{.V.Fixes.Level}}">{{.V.Fixes.Last}}</p>{{end}}
{{if and .V.Fixes.List (not .V.Fixes.Waiting)}}<ul class="correcoes">{{range .V.Fixes.List}}<li><form method="post" action="/painel/maquinas/{{$.ID}}/corrigir"><input type="hidden" name="correcao" value="{{.ID}}"><button class="sec" type="submit">{{.Label}}</button></form><span>{{.Hint}}{{if .Effect}} <b>{{.Effect}}</b>{{end}}</span></li>{{end}}</ul>{{end}}
</div>{{end}}{{end}}`))
}

// --- No robô do Telegram ---------------------------------------------------------------

const (
	tgFixMenu  = "correcao-lista" // o botão "Correções rápidas" do detalhe
	tgQuickFix = "correcao"       // uma correção: A a máquina, B o nome
)

func (a *api) tgFixButton(e equip, q jobs.QuickFix) []telegram.Button {
	label := q.Label + " em " + machineTitle(e) + "\n" + q.Hint
	if q.Effect != "" {
		label += " " + q.Effect
	}
	now := a.now()
	tok := a.tgStateNow().put(tgAction{Kind: tgQuickFix, A: e.ID, B: q.ID, Label: label, Expires: now.Add(tgListTTL)}, now)
	return []telegram.Button{{Text: "🔧 " + q.Label, Data: "a:" + tok}}
}

// tgFixMenuSend: as correções que servem à máquina, um botão cada.
func (a *api) tgFixMenuSend(ctx context.Context, c *telegram.Client, chat int64, id string) {
	e, found, err := a.tgMachine(ctx, id)
	var list []jobs.QuickFix
	if err == nil && found {
		list, err = a.quickFixesOf(ctx, id)
		list = supportFixes(list)
	}
	switch {
	case err != nil:
		a.logger.Error("Telegram: listar as correções rápidas", "error", err, "machine_id", id)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para montar a lista agora; tente de novo em instantes."), nil)
		return
	case !found:
		a.tgSend(ctx, c, chat, tgWarn("A máquina não está mais no inventário."), nil)
		return
	case len(list) == 0:
		a.tgSend(ctx, c, chat, tgWarn("O agente desta máquina é anterior às correções rápidas: atualize o agente."), nil)
		return
	}
	var kb telegram.Keyboard
	for _, q := range list {
		kb = append(kb, a.tgFixButton(e, q))
	}
	a.tgSend(ctx, c, chat, telegram.Fmt("🔧 <b>Correções rápidas em %s</b>\nCada uma pede confirmação e o código do autenticador:", machineTitle(e)), kb)
}

// tgQuickFixExecute: a correção confirmada, com as mesmas conferências do painel.
func (a *api) tgQuickFixExecute(ctx context.Context, l store.TelegramLink, id, fix string) string {
	rec, refusal, err := a.requestQuickFix(ctx, id, fix, l.Username)
	switch {
	case err != nil:
		a.logger.Error("Telegram: pedir a correção rápida", "error", err, "machine_id", id)
		return "Erro ao criar o job; nada foi pedido. Tente no painel."
	case refusal != "":
		return "Nada foi pedido: " + refusal + "."
	}
	a.logger.Info("job criado pelo Telegram", "job_id", rec.ID, "machine_id", id, "type", rec.Type, "correcao", fix, "username", l.Username)
	a.auditTelegram(ctx, l.Username, l.Source, "correcao.pedir", id, fmt.Sprintf("job %d · %s · %s", rec.ID, quickFixLabel(fix), tgViaTelegram))
	return fmt.Sprintf("%s pedido por %s: job %d. %s", quickFixLabel(fix), l.Username, rec.ID,
		a.tgWatchJob(ctx, l, id, rec.ID, "Aviso aqui quando terminar."))
}

// tgDiagnosisButtons: as correções que o diagnóstico sugeriu, cada uma num botão.
func (a *api) tgDiagnosisButtons(ctx context.Context, id string, findings []diagnose.Finding) (telegram.Keyboard, error) {
	list, err := a.quickFixesOf(ctx, id)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	e, found, err := a.tgMachine(ctx, id)
	if err != nil || !found {
		return nil, err
	}
	var kb telegram.Keyboard
	done := map[string]bool{}
	for _, f := range findings {
		i := slices.IndexFunc(list, func(q jobs.QuickFix) bool { return q.ID == f.Fix })
		if i < 0 || done[f.Fix] {
			continue
		}
		done[f.Fix] = true
		kb = append(kb, a.tgFixButton(e, list[i]))
	}
	return kb, nil
}
