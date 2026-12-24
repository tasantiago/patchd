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
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O administrador por tempo limitado (docs/admin-temporario.md): a pessoa precisa instalar um driver, e
// ninguém pode ir até lá. Um administrador do painel a põe no grupo de administradores do computador dela, do
// próprio pedido de ajuda ou da aba Segurança, e o agente a tira na hora marcada.

const (
	tempAdminTTL = time.Hour // desligado, o computador não dá o direito horas depois
	// tempAdminLate: passado este tempo do prazo sem o computador confirmar a saída, a tela alerta.
	tempAdminLate = 15 * time.Minute
	// tempAdminSettle: o estado colhido logo antes do job ainda não traz a pessoa.
	tempAdminSettle = 2 * time.Minute
	tempAdminDays   = 90 // o histórico na aba
)

var tempAdminTimes = []struct {
	Minutes int
	Label   string
}{{15, "15 minutos"}, {30, "30 minutos"}, {60, "1 hora"}, {120, "2 horas"}, {240, "4 horas"}, {480, "8 horas"}}

func tempAdminSpan(minutes int) string {
	for _, t := range tempAdminTimes {
		if t.Minutes == minutes {
			return t.Label
		}
	}
	return fmt.Sprintf("%d minutos", minutes)
}

// giveTempAdmin manda o job e guarda quem deu e por quê. refusal: por que nada foi feito.
func (a *api) giveTempAdmin(ctx context.Context, t store.TempAdmin) (refusal string, err error) {
	if a.jobKey == nil {
		return "o servidor está sem a chave de jobs", nil
	}
	if !protocol.ValidTempAdmin(t.Account) {
		return "a conta precisa ser a de uma pessoa (no Windows, DOMINIO\\usuario)", nil
	}
	if !slices.ContainsFunc(tempAdminTimes, func(x struct {
		Minutes int
		Label   string
	}) bool {
		return x.Minutes == t.Minutes
	}) {
		return "escolha por quanto tempo", nil
	}
	if err := protocol.CheckSuggestionText(t.Reason, 5, 300, false); err != nil {
		return "o motivo: " + err.Error(), nil
	}
	caps, err := a.store.MachineCapabilities(ctx, t.MachineID)
	if err != nil {
		return "", err
	}
	if !slices.Contains(caps, protocol.CapabilityTempAdmin) {
		return "este computador não aceita: agente anterior, Linux sem o sudo (instale-o), ou controlador de domínio", nil
	}
	if err := a.settleTempAdmins(ctx, t.MachineID); err != nil {
		return "", err
	}
	open, err := a.store.TempAdmins(ctx, store.TempAdminFilter{MachineID: t.MachineID, Open: true})
	if err != nil {
		return "", err
	}
	if slices.ContainsFunc(open, func(o store.TempAdmin) bool { return strings.EqualFold(o.Account, t.Account) }) {
		return store.ErrTempAdminOpen.Error(), nil
	}
	rec, err := a.tempAdminJob(ctx, t.MachineID, t.Account, t.Minutes, t.GivenBy)
	if err != nil {
		return "", err
	}
	t.JobID, t.GivenAt = rec.ID, a.now()
	if _, err := a.store.CreateTempAdmin(ctx, t); err != nil { // sem o registro, ninguém saberia quem deu
		_, cerr := a.store.CancelJob(context.WithoutCancel(ctx), rec.ID, t.GivenBy)
		if errors.Is(err, store.ErrTempAdminOpen) {
			return err.Error(), cerr
		}
		return "", errors.Join(err, cerr)
	}
	return "", nil
}

func (a *api) tempAdminJob(ctx context.Context, id, account string, minutes int, by string) (jobs.Record, error) {
	raw, err := json.Marshal(jobs.TempAdminParams{Account: account, Minutes: minutes})
	if err != nil {
		return jobs.Record{}, err
	}
	return jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeTempAdmin, TTL: tempAdminTTL, By: by, Params: raw}, a.now())
}

// tempAdminJobFinished: o computador respondeu ao job.
func (a *api) tempAdminJobFinished(ctx context.Context, job store.JobRow, state, detail string) {
	var j jobs.Job
	if json.Unmarshal([]byte(job.Payload), &j) != nil {
		return
	}
	p, err := jobs.ParseTempAdminParams(j.Params)
	if err != nil {
		return
	}
	open, err := a.store.TempAdmins(ctx, store.TempAdminFilter{MachineID: job.MachineID, Open: true})
	if err != nil {
		a.logger.Error("administrador por tempo limitado: ler", "machine_id", job.MachineID, "error", err)
		return
	}
	for _, t := range open {
		was, now := t.State, a.now()
		switch {
		case p.Minutes == 0 && strings.EqualFold(t.Account, p.Account) && state == jobs.StateDone:
			t.State, t.EndedAt, t.Result = store.TempAdminEnded, &now, "retirado antes do prazo por "+job.CreatedBy
		case t.JobID == job.ID && t.State == store.TempAdminSent && state == jobs.StateDone:
			until := now.Add(time.Duration(t.Minutes) * time.Minute)
			t.State, t.Since, t.Until = store.TempAdminActive, &now, &until
		case t.JobID == job.ID && t.State == store.TempAdminSent:
			t.State, t.EndedAt, t.Result = store.TempAdminFailed, &now, cmp.Or(detail, "o computador não fez")
		default:
			continue
		}
		if _, err := a.store.UpdateTempAdmin(ctx, t, was); err != nil {
			a.logger.Error("administrador por tempo limitado: guardar", "machine_id", job.MachineID, "error", err)
		}
	}
}

// settleTempAdmins fecha o que foi mandado e o computador nunca recebeu.
func (a *api) settleTempAdmins(ctx context.Context, id string) error {
	open, err := a.store.TempAdmins(ctx, store.TempAdminFilter{MachineID: id, Open: true})
	if err != nil {
		return err
	}
	for _, t := range open {
		if t.State != store.TempAdminSent {
			continue
		}
		if _, err := a.store.ExpireJobs(ctx, a.now()); err != nil {
			return err
		}
		j, found, err := a.store.JobForMachine(ctx, t.MachineID, t.JobID)
		if err != nil {
			return err
		}
		if found && !jobs.Final(j.State) {
			continue
		}
		now := a.now()
		switch {
		case found && j.State == jobs.StateDone: // o resultado chegou e a gravação falhou: o próximo check-in acerta o prazo
			until := now.Add(time.Duration(t.Minutes) * time.Minute)
			t.State, t.Since, t.Until = store.TempAdminActive, &now, &until
		case found && j.DeliveredAt != nil && (j.State == jobs.StateExpired || j.State == jobs.StateCanceled):
			t.State, t.EndedAt, t.Result = store.TempAdminFailed, &now, "o computador recebeu e não respondeu; se a pessoa entrou, o próximo contato diz"
		default:
			t.State, t.EndedAt, t.Result = store.TempAdminFailed, &now, "o computador não apareceu no prazo: nada mudou"
		}
		if _, err := a.store.UpdateTempAdmin(ctx, t, store.TempAdminSent); err != nil {
			return err
		}
	}
	return nil
}

func takeTempAdmins(st *protocol.MachineState) (list []protocol.TempAdmin, told bool) {
	if st == nil {
		return nil, false
	}
	list = protocol.ClipTempAdmins(st.TempAdmins)
	st.TempAdmins = nil
	return list, true
}

// noteTempAdmins confere o que o computador diz com o que está guardado: quem saiu, e até quando fica quem
// está. É um extra do check-in: a falha vai para o log.
func (a *api) noteTempAdmins(r *http.Request, id string, caps []string, list []protocol.TempAdmin, told bool) {
	if !told || !slices.Contains(caps, protocol.CapabilityTempAdmin) {
		return
	}
	ctx := r.Context()
	open, err := a.store.TempAdmins(ctx, store.TempAdminFilter{MachineID: id, Open: true})
	if err != nil {
		a.logger.Error("administrador por tempo limitado: ler", "machine_id", id, "error", err, "request_id", RequestID(ctx))
		return
	}
	now := a.now()
	for _, t := range open {
		was := t
		i := slices.IndexFunc(list, func(x protocol.TempAdmin) bool { return strings.EqualFold(x.Account, t.Account) })
		switch {
		case i >= 0:
			since, until := list[i].Since.UTC(), list[i].Until.UTC()
			t.State, t.Since, t.Until, t.Result = store.TempAdminActive, &since, &until, list[i].Problem
			if was.State == t.State && was.Until != nil && was.Until.Equal(until) && was.Result == t.Result {
				continue
			}
		case t.State == store.TempAdminActive && t.Since != nil && now.Sub(*t.Since) > tempAdminSettle:
			t.State, t.EndedAt, t.Result = store.TempAdminEnded, &now, "saiu antes do prazo"
			if t.Until != nil && !now.Before(t.Until.Add(-tempAdminSettle)) {
				t.Result = "o prazo acabou"
			}
		default:
			continue
		}
		if _, err := a.store.UpdateTempAdmin(ctx, t, was.State); err != nil {
			a.logger.Error("administrador por tempo limitado: guardar", "machine_id", id, "error", err, "request_id", RequestID(ctx))
			return
		}
	}
}

// --- No painel ---------------------------------------------------------------------------

type tempAdminRow struct {
	ID                                                     int64
	MachineID, Machine, Account, State, Class, When, Until string
	By, Reason, Result, Ticket                             string
	CanStop                                                bool
}

type tempAdminView struct {
	ID, Error string
	Admin     bool
	Can       bool
	Lack      *linuxPiece // o que falta para dar, no Linux
	People    []string    // quem está conectado: a escolha do formulário
	Account   string      // já escolhida (a do pedido)
	Person    string
	Ticket    int64
	Reason    string
	Times     []struct {
		Minutes int
		Label   string
	}
	Rows []tempAdminRow
}

func (a *api) tempAdminRowOf(t store.TempAdmin, admin bool, names map[string]string) tempAdminRow {
	r := tempAdminRow{ID: t.ID, MachineID: t.MachineID, Machine: cmp.Or(names[t.MachineID], short(t.MachineID)), Account: t.Account, When: a.stamp(t.GivenAt), By: t.GivenBy, Reason: t.Reason, Result: t.Result,
		CanStop: admin && t.Open()}
	if t.TicketID > 0 {
		r.Ticket = fmt.Sprintf("/painel/atendimento/%d", t.TicketID)
	}
	switch t.State {
	case store.TempAdminSent:
		r.State, r.Class = "esperando o computador", "atencao"
	case store.TempAdminActive:
		r.State, r.Class = "administrador agora", "atencao"
		if t.Until != nil {
			r.Until = a.stamp(*t.Until)
			if a.now().Sub(*t.Until) > tempAdminLate {
				r.State, r.Class, r.Result = "o prazo acabou, sem confirmação", "grave", cmp.Or(t.Result, "o computador ainda não disse que a pessoa saiu; confira se ele está ligado e com o agente")
			}
		}
	case store.TempAdminEnded:
		r.State = "encerrado"
		if t.EndedAt != nil {
			r.Until = a.stamp(*t.EndedAt)
		}
	default:
		r.State = "não foi dado"
	}
	return r
}

func (a *api) tempAdminTab(ctx context.Context, id string, admin bool) (v tempAdminView, waiting bool, err error) {
	v = tempAdminView{ID: id, Admin: admin, Times: tempAdminTimes}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return v, false, err
	}
	v.Can = a.jobKey != nil && slices.Contains(caps, protocol.CapabilityTempAdmin)
	if v.Lack, err = a.linuxLack(ctx, id, caps, protocol.CapabilityTempAdmin); err != nil {
		return v, false, err
	}
	if err := a.settleTempAdmins(ctx, id); err != nil {
		return v, false, err
	}
	list, err := a.store.TempAdmins(ctx, store.TempAdminFilter{MachineID: id, Since: a.now().AddDate(0, 0, -tempAdminDays), Limit: 20})
	if err != nil {
		return v, false, err
	}
	for _, t := range list {
		v.Rows = append(v.Rows, a.tempAdminRowOf(t, admin, nil))
		waiting = waiting || t.State == store.TempAdminSent && a.now().Sub(t.GivenAt) < diagnosisRefreshFor
	}
	h, _, err := a.store.HostState(ctx, id)
	if err != nil {
		return v, false, err
	}
	if h.State != nil {
		for _, u := range h.State.Users {
			if protocol.ValidTempAdmin(u.Account) && !slices.Contains(v.People, u.Account) {
				v.People = append(v.People, u.Account)
			}
		}
	}
	return v, waiting, nil
}

// tempAdminFor: o quadro no pedido de ajuda. Can falso: não aparece.
func (a *api) tempAdminFor(ctx context.Context, t helpdesk.Ticket, admin bool) (v tempAdminView, err error) {
	if !admin || t.MachineID == "" || !protocol.HelpOpen(t.State) || !protocol.ValidTempAdmin(t.Account) {
		return v, nil
	}
	if v, _, err = a.tempAdminTab(ctx, t.MachineID, admin); err != nil {
		return v, err
	}
	v.Account, v.Person, v.Ticket, v.Reason = t.Account, cmp.Or(t.Person, t.Account), t.ID, fmt.Sprintf("pedido nº %d: %s", t.ID, protocol.HelpCategoryLabel(t.Category))
	v.Rows = slices.DeleteFunc(v.Rows, func(r tempAdminRow) bool { return !r.CanStop || !strings.EqualFold(r.Account, t.Account) })
	return v, nil
}

// tempAdminsNow: quem é administrador por tempo limitado agora, no parque.
func (a *api) tempAdminsNow(ctx context.Context, names map[string]string) ([]tempAdminRow, error) {
	open, err := a.store.TempAdmins(ctx, store.TempAdminFilter{Open: true, Limit: 100})
	var out []tempAdminRow
	for _, t := range open {
		out = append(out, a.tempAdminRowOf(t, false, names))
	}
	return out, err
}

func tempAdminBack(id string, ticket int64, why string) string {
	q := url.Values{}
	if why != "" {
		q.Set("admin-tempo-erro", why)
	}
	if ticket > 0 {
		if why == "" {
			q.Set("feito", "1")
		}
		return fmt.Sprintf("/painel/atendimento/%d?%s#admin-tempo", ticket, q.Encode())
	}
	q.Set("aba", "seguranca")
	return machinePath(id) + "?" + q.Encode() + "#admin-tempo"
}

// tempAdminGiveAction: POST /painel/maquinas/{id}/admin-tempo (conta, minutos, motivo, pedido).
func (a *api) tempAdminGiveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	minutes, _ := strconv.Atoi(r.PostFormValue("minutos"))
	ticket, _ := strconv.ParseInt(r.PostFormValue("pedido"), 10, 64)
	t := store.TempAdmin{MachineID: id, Account: strings.TrimSpace(r.PostFormValue("conta")), Minutes: minutes, Reason: strings.Join(strings.Fields(r.PostFormValue("motivo")), " "), GivenBy: s.Username}
	refusal := ""
	if ticket > 0 { // a conta e o computador são os do pedido, e não os do formulário
		x, _, ok, err := a.store.HelpTicket(ctx, ticket)
		if err != nil {
			a.internalError(w, r, "ler o pedido de ajuda", err)
			return
		}
		if !ok || x.MachineID != id {
			http.NotFound(w, r)
			return
		}
		t.TicketID, t.Account = ticket, x.Account
	} else {
		h, _, err := a.store.HostState(ctx, id)
		if err != nil {
			a.internalError(w, r, "ler quem usa o computador", err)
			return
		}
		if h.State == nil || !slices.ContainsFunc(h.State.Users, func(u protocol.LoggedUser) bool { return strings.EqualFold(u.Account, t.Account) }) {
			refusal = "a pessoa precisa estar com a sessão aberta neste computador"
		}
	}
	if refusal == "" {
		var err error
		if refusal, err = a.giveTempAdmin(ctx, t); errors.Is(err, jobs.ErrMachineUnavailable) {
			http.NotFound(w, r)
			return
		} else if err != nil {
			a.internalError(w, r, "dar administrador por tempo limitado", err)
			return
		}
	}
	if refusal == "" {
		a.logger.Warn("administrador por tempo limitado: dado", "machine_id", id, "conta", t.Account, "minutos", minutes, "username", s.Username, "request_id", RequestID(ctx))
		a.audit(r, s, "admin_tempo.dar", id, fmt.Sprintf("%s por %s; motivo: %s", t.Account, tempAdminSpan(minutes), t.Reason))
		if ticket > 0 {
			text := fmt.Sprintf("Em um minuto, e por %s, você será administrador deste computador. Quando o computador pedir a senha de um administrador, digite o seu próprio usuário (%s) e a sua senha. Não precisa sair da conta. Depois do prazo, volta ao normal sozinho.", tempAdminSpan(minutes), t.Account)
			if _, why, err := a.helpAct(ctx, ticket, helpdesk.Reply, s.Username, text); err != nil || why != "" {
				a.logger.Warn("administrador por tempo limitado: a pessoa não foi avisada no pedido", "pedido", ticket, "motivo", why, "error", err)
			}
		}
	}
	http.Redirect(w, r, tempAdminBack(id, ticket, refusal), http.StatusSeeOther)
}

// tempAdminStopAction: POST /painel/maquinas/{id}/admin-tempo/{n}/tirar (pedido).
func (a *api) tempAdminStopAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	n, err := strconv.ParseInt(r.PathValue("n"), 10, 64)
	if !machineIDPattern.MatchString(id) || err != nil {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 1024)
	ctx := r.Context()
	ticket, _ := strconv.ParseInt(r.PostFormValue("pedido"), 10, 64)
	list, err := a.store.TempAdmins(ctx, store.TempAdminFilter{MachineID: id, Open: true})
	if err != nil {
		a.internalError(w, r, "ler quem é administrador", err)
		return
	}
	i := slices.IndexFunc(list, func(t store.TempAdmin) bool { return t.ID == n })
	if i < 0 { // já saiu: nada a fazer
		http.Redirect(w, r, tempAdminBack(id, ticket, ""), http.StatusSeeOther)
		return
	}
	if a.jobKey == nil {
		http.Redirect(w, r, tempAdminBack(id, ticket, "o servidor está sem a chave de jobs"), http.StatusSeeOther)
		return
	}
	if _, err := a.tempAdminJob(ctx, id, list[i].Account, 0, s.Username); errors.Is(err, jobs.ErrMachineUnavailable) {
		http.NotFound(w, r)
		return
	} else if err != nil {
		a.internalError(w, r, "tirar o administrador por tempo limitado", err)
		return
	}
	a.audit(r, s, "admin_tempo.tirar", id, list[i].Account)
	http.Redirect(w, r, tempAdminBack(id, ticket, ""), http.StatusSeeOther)
}

func init() {
	template.Must(pages.New("admin-tempo").Parse(`{{define "admin-tempo"}}{{if or .Can .Rows .Error (and .Admin .Lack)}}<div class="card" id="admin-tempo"><div class="card-cab"><h2>Administrador por tempo limitado</h2><span class="muted">sai sozinho na hora marcada</span></div>
{{if .Error}}<p class="aviso erro" role="alert">Nada foi feito: {{.Error}}.</p>{{end}}
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Quem</th><th>Situação</th><th>Até</th><th>Dado por</th></tr></thead><tbody>{{range .Rows}}<tr><td>{{.Account}}</td><td><span class="nivel-pill {{.Class}}">{{.State}}</span>{{if .Result}}<br><small class="muted">{{.Result}}</small>{{end}}</td><td class="nowrap">{{.Until}}{{if .CanStop}}<form class="acao" method="post" action="/painel/maquinas/{{$.ID}}/admin-tempo/{{.ID}}/tirar">{{if $.Ticket}}<input type="hidden" name="pedido" value="{{$.Ticket}}">{{end}}<button class="sec" type="submit">Tirar agora</button></form>{{end}}</td><td class="col-texto">{{.By}}, {{.When}}<br><small class="muted">{{if .Ticket}}<a href="{{.Ticket}}">{{.Reason}}</a>{{else}}{{.Reason}}{{end}}</small></td></tr>{{end}}</tbody></table></div>{{end}}
{{if .Admin}}{{template "peca-linux" .Lack}}{{end}}{{if and .Admin .Can}}{{if or .Account .People}}{{if not (and .Account .Rows)}}<form class="formulario" method="post" action="/painel/maquinas/{{.ID}}/admin-tempo">
{{if .Account}}<input type="hidden" name="pedido" value="{{.Ticket}}"><p>Deixa <b>{{.Person}}</b> instalar o que precisa neste computador, sem ninguém ir até lá. A pessoa é avisada aqui no pedido: quando o computador pedir a senha de um administrador, ela usa a dela.</p>
{{else}}<div class="campo"><label for="at-conta">Quem</label><select id="at-conta" name="conta">{{range .People}}<option>{{.}}</option>{{end}}</select></div>{{end}}
<div class="campo"><label for="at-motivo">Motivo</label><input id="at-motivo" name="motivo" value="{{.Reason}}" required minlength="5" maxlength="300" placeholder="o chamado, o que vai instalar"></div>
<div class="campo"><label for="at-tempo">Por quanto tempo</label><select id="at-tempo" name="minutos">{{range .Times}}<option value="{{.Minutes}}"{{if eq .Minutes 60}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<p class="acoes"><button class="perigo" type="submit">Dar administrador</button></p></form>{{end}}{{else}}<p class="muted">Ninguém está com a sessão aberta neste computador.</p>{{end}}{{end}}</div>{{end}}{{end}}
{{define "admins-agora"}}{{if .}}<div class="card" id="admins-agora"><div class="card-cab"><h2>Administradores por tempo limitado, agora</h2></div><div class="tabela"><table><thead><tr><th>Computador</th><th>Quem</th><th>Situação</th><th>Até</th><th>Dado por</th></tr></thead><tbody>{{range .}}<tr><td><a href="/painel/maquinas/{{.MachineID}}?aba=seguranca#admin-tempo">{{.Machine}}</a></td><td>{{.Account}}</td><td><span class="nivel-pill {{.Class}}">{{.State}}</span></td><td class="nowrap">{{.Until}}</td><td class="col-texto">{{.By}}: {{.Reason}}</td></tr>{{end}}</tbody></table></div></div>{{end}}{{end}}`))
}
