package api

import (
	"cmp"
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

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/selfservice"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Autoatendimento no painel (Aula 17.7): o que os usuários pediram, como terminou e o que
// foi recusado, em Automação › Autoatendimento. É a visão da TI sobre a loja: quais
// programas saem mais, onde a instalação falha e quem esbarra na oferta.

const (
	ssReportJobs     = 500 // pedidos lidos do período
	ssReportRefusals = 30  // recusas mostradas
	ssReportTop      = 8   // programas no "mais pedidos"
)

var ssReportPeriods = []int{7, 30, 90}

// A lista de pedidos: os itens por página e as situações do filtro (a do job, uma por uma).
var (
	ssPerPage    = []int{25, 50, 100}
	ssSituations = []string{jobs.StatePending, jobs.StateDelivered, jobs.StateDone, jobs.StatePostponed, jobs.StateFailed,
		jobs.StateRejected, jobs.StateExpired, jobs.StateCanceled, jobs.StateDismissed}
)

// ssQuery: o filtro da lista de pedidos, como vai na URL.
type ssQuery struct {
	Days                int
	Group, Situation, Q string // o grupo (os cartões), a situação do job e a busca
	Page, Per           int
}

func (q ssQuery) href() string {
	v := url.Values{"dias": {strconv.Itoa(q.Days)}}
	if q.Group != "" {
		v.Set("estado", q.Group)
	}
	if q.Situation != "" {
		v.Set("situacao", q.Situation)
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.Per != ssPerPage[1] {
		v.Set("por", strconv.Itoa(q.Per))
	}
	if q.Page > 1 {
		v.Set("pagina", strconv.Itoa(q.Page))
	}
	return "/painel/autoatendimento?" + v.Encode() + "#pedidos"
}

type ssKPI struct {
	Label, Sub, Color, Filter string
	Href                      string // o link do cartão, quando não é o filtro da lista (a fila, as sugestões)
	N                         int
	Active                    bool
}

type ssReqRow struct {
	ID                                     int64
	When, User, MachineID, Short, Name     string
	What, State, StateLabel, Detail, Group string
	UserName                               string // o nome de exibição da conta (vazio: só a conta)
}

type ssRefusalRow struct {
	When, User, MachineID, Short, Detail string
	UserName                             string
}

type ssTopRow struct {
	Name string
	N    int
}

type ssReportView struct {
	pageBase
	// O filtro e as páginas da lista de pedidos.
	Situation, Q      string
	Situations, Pers  []optView
	HasFilter         bool
	Range, Prev, Next string
	ClearHref         string
	Hidden            []optView      // o período e o grupo, no formulário do filtro
	Waiting           []ssWaitingRow // Aula 18.3
	Suggestions       []ssSuggestRow // sugestões de programa (selfservicesuggest.go)
	SuggestionsHidden int            // abertas que ficaram fora da lista (as mais antigas)
	WaitingHidden     int            // pedidos aguardando que ficaram fora da lista (os mais antigos)
	JobsCapped        int            // o período tem mais pedidos que os lidos: os números contam estes
	Answers           []optAnswer
	Days              int
	Periods           []int
	Filter            string
	KPIs              []ssKPI
	Users             int
	Rows              []ssReqRow
	Shown             int
	Total             int
	Refusals          []ssRefusalRow
	Top               []ssTopRow
}

// ssGroup agrupa os estados do job como a TI lê o resultado de um pedido.
func ssGroup(state string) string {
	switch state {
	case jobs.StatePending, jobs.StateDelivered:
		return "andamento"
	case jobs.StateDone, jobs.StateDismissed:
		return "concluido"
	case jobs.StatePostponed:
		return "adiado"
	default: // falhou, rejeitado, expirado, cancelado
		return "falha"
	}
}

func (a *api) selfServiceReportPage(w http.ResponseWriter, r *http.Request) {
	b := a.base(r, "Pedidos de software", "autoatendimento")
	q := r.URL.Query()
	switch q.Get("msg") { // Aula 18.3: o resultado da decisão
	case "aprovado":
		if n, err := strconv.ParseInt(q.Get("job"), 10, 64); err == nil && n > 0 {
			b.Flash = "Pedido aprovado: job " + strconv.FormatInt(n, 10) + " criado, com o usuário como autor. A máquina recebe no próximo contato."
		}
	case "recusado":
		b.Flash = "Pedido recusado. O usuário vê o motivo em Meus pedidos, na Central de software."
	case "sugestao":
		b.Flash = "Resposta enviada. O usuário vê em Meus pedidos, na Central de software (e o ícone avisa)."
	}
	a.renderSSReport(w, r, http.StatusOK, b)
}

func (a *api) renderSSReport(w http.ResponseWriter, r *http.Request, status int, b pageBase) {
	v := ssReportView{pageBase: b, Days: 30, Periods: ssReportPeriods}
	if d, err := strconv.Atoi(r.URL.Query().Get("dias")); err == nil && slices.Contains(ssReportPeriods, d) {
		v.Days = d
	}
	switch f := r.URL.Query().Get("estado"); f {
	case "andamento", "concluido", "adiado", "falha":
		v.Filter = f
	}
	sq := ssQuery{Days: v.Days, Group: v.Filter, Per: ssPerPage[1], Page: 1}
	if st := r.URL.Query().Get("situacao"); slices.Contains(ssSituations, st) {
		sq.Situation = st
	}
	sq.Q = texto.Clip(strings.TrimSpace(r.URL.Query().Get("q")), maxSearchLen)
	if n, _ := strconv.Atoi(r.URL.Query().Get("por")); slices.Contains(ssPerPage, n) {
		sq.Per = n
	}
	if n, _ := strconv.Atoi(r.URL.Query().Get("pagina")); n > 1 {
		sq.Page = n
	}
	v.Situation, v.Q, v.HasFilter = sq.Situation, sq.Q, sq.Situation != "" || sq.Q != ""
	v.ClearHref = ssQuery{Days: v.Days, Group: v.Filter, Per: sq.Per, Page: 1}.href()
	v.Hidden = []optView{{Value: "dias", Label: strconv.Itoa(v.Days)}}
	if v.Filter != "" {
		v.Hidden = append(v.Hidden, optView{Value: "estado", Label: v.Filter})
	}
	a.expireJobs(r)
	since := a.now().Add(-time.Duration(v.Days) * 24 * time.Hour)
	list, err := a.store.SelfServiceJobs(r.Context(), since, ssReportJobs+1)
	if err != nil {
		a.internalError(w, r, "listar pedidos do autoatendimento", err)
		return
	}
	// "Tente resolver agora" (helpdesk_selffix.go) também sai pela Central, mas não é um programa.
	list = slices.DeleteFunc(list, func(j store.JobRow) bool { return j.Type == jobs.TypeQuickFix })
	if len(list) > ssReportJobs { // há mais no período: os números contam os mais recentes, e a página diz
		list, v.JobsCapped = list[:ssReportJobs], ssReportJobs
	}
	machines, err := a.store.Machines(r.Context())
	if err != nil {
		a.internalError(w, r, "listar máquinas", err)
		return
	}
	names := make(map[string]string, len(machines))
	for _, m := range machines {
		names[m.ID] = dash(m.Hostname)
	}
	// O nome de exibição de cada conta (o do AD, dos conectados nas máquinas): sem ele, a conta.
	people, err := a.store.UserDisplayNames(r.Context())
	if err != nil {
		a.logger.Warn("autoatendimento: nomes dos usuários", "error", err)
		people = map[string]string{}
	}
	// A conta sem domínio (Mac e Linux) é só daquela máquina: o nome visto nela.
	person := func(machineID, account string) string {
		if !strings.Contains(account, `\`) {
			return people[store.DisplayNameKey(machineID, account)]
		}
		return people[strings.ToLower(account)]
	}
	appNames := map[string]string{}
	if a.tpManifest != nil {
		for _, rule := range a.offerRules() {
			appNames[rule.ID] = rule.Name
		}
	}

	count := map[string]int{}
	situation := map[string]int{} // por situação do job, dentro do grupo escolhido
	users := map[string]bool{}
	top := map[string]int{}
	now := a.now()
	for _, j := range list {
		g := ssGroup(j.State)
		count[g]++
		user := strings.TrimPrefix(j.CreatedBy, store.SelfServiceAuthorPrefix)
		users[strings.ToLower(user)] = true
		app, what := ssWhat(j, appNames, a.panelLocation())
		if app != "" {
			top[app]++
		}
		if v.Filter != "" && g != v.Filter {
			continue
		}
		situation[j.State]++
		if sq.Situation != "" && j.State != sq.Situation {
			continue
		}
		name := "—"
		if n, ok := names[j.MachineID]; ok {
			name = n
		}
		if sq.Q != "" && !ssMatches(sq.Q, user, person(j.MachineID, user), name, j.MachineID, what) {
			continue
		}
		v.Rows = append(v.Rows, ssReqRow{ID: j.ID, When: ago(now.Sub(j.CreatedAt)), User: user, UserName: person(j.MachineID, user), MachineID: j.MachineID,
			Short: short(j.MachineID), Name: name, What: what, State: j.State, StateLabel: stateLabel(j.State),
			Detail: dash(j.Detail), Group: g})
	}
	v.Total, v.Users = len(list), len(users)
	kpi := func(label, sub, color, filter string, n int) ssKPI {
		return ssKPI{Label: label, Sub: sub, Color: color, Filter: filter, N: n, Active: v.Filter == filter}
	}
	v.KPIs = []ssKPI{
		kpi("Pedidos atendidos", "viraram job", "", "", len(list)),
		kpi("Em andamento", "na fila ou instalando", "v-cinza", "andamento", count["andamento"]),
		kpi("Concluídos", "inclui reinício não necessário", "v-verde", "concluido", count["concluido"]),
		kpi("Adiados", "programa aberto na hora", "v-laranja", "adiado", count["adiado"]),
		kpi("Não deram certo", "falhou, recusado pelo agente, expirou", "v-vermelho", "falha", count["falha"]),
	}

	ev, err := a.store.AuditEvents(r.Context(), store.AuditFilter{Action: "autoatendimento.recusado", Since: since, Limit: ssReportRefusals})
	if err != nil {
		a.internalError(w, r, "listar recusas do autoatendimento", err)
		return
	}
	for _, e := range ev {
		v.Refusals = append(v.Refusals, ssRefusalRow{When: ago(now.Sub(e.At)), User: e.Username, UserName: person(e.Target, e.Username), MachineID: e.Target,
			Short: short(e.Target), Detail: e.Detail})
	}
	for n, c := range top {
		v.Top = append(v.Top, ssTopRow{Name: n, N: c})
	}
	slices.SortFunc(v.Top, func(x, y ssTopRow) int { return cmp.Or(cmp.Compare(y.N, x.N), strings.Compare(x.Name, y.Name)) })
	if len(v.Top) > ssReportTop {
		v.Top = v.Top[:ssReportTop]
	}
	v.Shown = len(v.Rows)
	// A situação (com quantos há, no grupo) e os itens por página, para o formulário.
	v.Situations = []optView{{Value: "", Label: "Qualquer situação", Selected: sq.Situation == ""}}
	for _, st := range ssSituations {
		if situation[st] > 0 || st == sq.Situation {
			v.Situations = append(v.Situations, optView{Value: st, Label: fmt.Sprintf("%s (%d)", stateLabel(st), situation[st]), Selected: st == sq.Situation})
		}
	}
	for _, n := range ssPerPage {
		v.Pers = append(v.Pers, optView{Value: strconv.Itoa(n), Label: strconv.Itoa(n), Selected: n == sq.Per})
	}
	// As páginas.
	page, pages := pageOf(strconv.Itoa(sq.Page), len(v.Rows), sq.Per)
	from, to := (page-1)*sq.Per, min(page*sq.Per, len(v.Rows))
	if len(v.Rows) > 0 {
		v.Range = fmt.Sprintf("%d–%d de %d", from+1, to, len(v.Rows))
	}
	at := func(n int) string { c := sq; c.Page = n; return c.href() }
	if page > 1 {
		v.Prev = at(page - 1)
	}
	if page < pages {
		v.Next = at(page + 1)
	}
	v.Rows = v.Rows[from:to]

	// Aula 18.3: os pedidos que esperam a TI, de todas as máquinas.
	if _, err := a.store.ExpireSelfServiceRequests(r.Context(), now.Add(-store.RequestTTL), now); err != nil {
		a.internalError(w, r, "expirar pedidos do autoatendimento", err)
		return
	}
	// Lidos até o teto do contador do menu, para o cartão contar todos; a lista mostra os
	// ssReportWaiting mais novos e avisa dos que ficaram fora (os mais antigos, perto de expirar).
	waiting, err := a.store.SelfServiceRequests(r.Context(), store.RequestFilter{Waiting: true, Limit: ssSuggestCount})
	if err != nil {
		a.internalError(w, r, "listar pedidos que esperam a TI", err)
		return
	}
	waitingN := len(waiting)
	if len(waiting) > ssReportWaiting {
		waiting, v.WaitingHidden = waiting[:ssReportWaiting], len(waiting)-ssReportWaiting
	}
	for _, q := range waiting {
		name := appNames[q.AppID]
		if name == "" {
			name = q.AppID
		}
		mname := "—"
		if n, ok := names[q.MachineID]; ok {
			mname = n
		}
		v.Waiting = append(v.Waiting, ssWaitingRow{ID: q.ID, When: ago(now.Sub(q.CreatedAt)), User: q.Account, UserName: person(q.MachineID, q.Account), MachineID: q.MachineID,
			Short: short(q.MachineID), Name: mname, What: name + " " + q.Version, Action: q.Action,
			Expires: untilText(q.CreatedAt.Add(store.RequestTTL).Sub(now))})
	}
	sugs, news, hidden, err := a.ssSuggestions(r, names, person)
	if err != nil {
		a.internalError(w, r, "listar as sugestões de programa", err)
		return
	}
	v.Suggestions, v.SuggestionsHidden, v.Answers = sugs, hidden, ssAnswers()
	waitingHref := ""
	if len(v.Waiting) > 0 { // o quadro só existe com pedido esperando
		waitingHref = "#aprovacao"
	}
	v.KPIs = append([]ssKPI{{Label: "Aguardando a TI", Sub: "pedidos com aprovação", Color: "v-laranja", Href: waitingHref, N: waitingN},
		{Label: "Sugestões novas", Sub: "programas que não estão na loja", Color: "v-laranja", Href: "#sugestoes", N: news}}, v.KPIs...)
	a.render(w, r, status, "autoatendimento-painel", v)
}

// ssReportWaiting: pedidos aguardando mostrados de uma vez.
const ssReportWaiting = 100

type ssWaitingRow struct {
	ID                                       int64
	When, User, MachineID, Short, Name, What string
	Action, Expires                          string
	UserName                                 string
}

func (a *api) ssRequestID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil && id > 0
}

// approveSelfServiceAction aprova um pedido (admin). Sem dar certo, a página volta com o
// motivo, e o pedido continua aguardando.
func (a *api) approveSelfServiceAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := a.ssRequestID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	res, why, err := a.selfService().Approve(r.Context(), id, s.Username)
	switch {
	case errors.Is(err, selfservice.ErrNotFound):
		http.NotFound(w, r)
		return
	case errors.Is(err, selfservice.ErrOff):
		why = "o autoatendimento está desligado neste servidor (sem a chave de jobs ou sem as regras de terceiros)"
	case err != nil:
		a.internalError(w, r, "aprovar pedido do autoatendimento", err)
		return
	}
	if why != "" {
		b := a.baseFor(r.Context(), s, "Autoatendimento", "autoatendimento")
		b.Error = fmt.Sprintf("Pedido nº %d não aprovado: %s", id, why)
		a.renderSSReport(w, r, http.StatusUnprocessableEntity, b)
		return
	}
	q := res.Request
	a.audit(r, s, "autoatendimento.aprovar", q.MachineID,
		fmt.Sprintf("pedido %d · job %d · %s %s · %s · de %s", q.ID, res.Job.ID, q.AppID, q.Version, q.Action, q.Account))
	a.logger.Info("autoatendimento: pedido aprovado", "pedido", q.ID, "job_id", res.Job.ID, "machine_id", q.MachineID, "app", q.AppID,
		"username", s.Username, "request_id", RequestID(r.Context()))
	http.Redirect(w, r, fmt.Sprintf("/painel/autoatendimento?msg=aprovado&job=%d", res.Job.ID), http.StatusSeeOther)
}

// refuseSelfServiceAction recusa um pedido (admin), com o motivo.
func (a *api) refuseSelfServiceAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := a.ssRequestID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	q, why, err := a.selfService().Refuse(r.Context(), id, s.Username, r.PostFormValue("motivo"))
	switch {
	case errors.Is(err, selfservice.ErrNotFound):
		http.NotFound(w, r)
		return
	case err != nil:
		a.internalError(w, r, "recusar pedido do autoatendimento", err)
		return
	}
	if why != "" {
		b := a.baseFor(r.Context(), s, "Autoatendimento", "autoatendimento")
		b.Error = fmt.Sprintf("Pedido nº %d: %s", id, why)
		a.renderSSReport(w, r, http.StatusUnprocessableEntity, b)
		return
	}
	a.audit(r, s, "autoatendimento.reprovar", q.MachineID,
		fmt.Sprintf("pedido %d · %s %s · %s · de %s · motivo: %s", q.ID, q.AppID, q.Version, q.Action, q.Account, dash(q.Note)))
	http.Redirect(w, r, "/painel/autoatendimento?msg=recusado", http.StatusSeeOther)
}

// ssWhat descreve o pedido pelos parâmetros assinados: o programa ("7-Zip"; vazio no
// reinício) e o texto da linha ("7-Zip 26.04", "reinício às 18:00").
func ssWhat(j store.JobRow, appNames map[string]string, loc *time.Location) (app, what string) {
	var payload jobs.Job
	_ = json.Unmarshal([]byte(j.Payload), &payload)
	switch j.Type {
	case jobs.TypeThirdParty:
		p, err := jobs.ParseThirdPartyParams(payload.Params)
		if err != nil {
			return "", "programa"
		}
		name := appNames[p.App]
		if name == "" {
			name = p.App
		}
		return name, name + " " + p.Version
	case jobs.TypeInstall:
		if p, ok := jobInstall(j); ok {
			return p.Name, p.Name
		}
		return "", "programa"
	case jobs.TypeReboot:
		p, err := jobs.ParseRebootParams(payload.Params)
		if err == nil && p.At != nil {
			return "", "reinício às " + p.At.In(loc).Format("15:04")
		}
		return "", "reinício agora"
	}
	return "", typeLabel(j.Type)
}

// ssMatches: a busca da lista de pedidos, sem diferença de maiúsculas, na conta, no nome de
// quem pediu, no nome da máquina, no ID dela e no pedido (o programa e a versão).
func ssMatches(q string, fields ...string) bool {
	q = strings.ToLower(q)
	return slices.ContainsFunc(fields, func(f string) bool { return strings.Contains(strings.ToLower(f), q) })
}

// ss-usuario: o nome de exibição (o do AD, pelos usuários conectados nas máquinas) e, embaixo,
// a conta; sem o nome, só a conta.
var _ = template.Must(pages.New("ss-usuario").Parse(`{{if .UserName}}{{.UserName}}<br><span class="muted">({{.User}})</span>{{else}}{{.User}}{{end}}`))

var _ = template.Must(pages.New("autoatendimento-painel").Parse(`{{template "topo" .}}
<h1>Automação <span class="muted">› Autoatendimento</span></h1>
{{template "automacao-abas" "autoatendimento"}}
<p class="muted">O que os usuários pediram pela Central de software. A oferta (quem pode pedir o quê) fica em Configuração › Autoatendimento.
Período: {{range .Periods}}{{if eq . $.Days}}<b>{{.}} dias</b>{{else}}<a href="?dias={{.}}{{if $.Filter}}&amp;estado={{$.Filter}}{{end}}">{{.}} dias</a>{{end}} {{end}}</p>
{{if .JobsCapped}}<p class="muted">Os números contam os {{.JobsCapped}} pedidos mais recentes do período; há mais. Para ver todos, escolha um período menor.</p>{{end}}
<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{if .Href}}{{.Href}}{{else}}?dias={{$.Days}}{{if .Filter}}&amp;estado={{.Filter}}{{end}}{{if $.Q}}&amp;q={{$.Q}}{{end}}#pedidos{{end}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{cor .Color .N}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}
<li><div class="kpi"><span class="kpi-rot">Recusados</span><span class="kpi-val v-cinza">{{len .Refusals}}{{if ge (len .Refusals) 30}}+{{end}}</span><span class="kpi-sub">pedidos fora da oferta ou da regra</span></div></li>
<li><div class="kpi"><span class="kpi-rot">Usuários</span><span class="kpi-val">{{.Users}}</span><span class="kpi-sub">com algum pedido atendido</span></div></li></ul>
{{if .Waiting}}<div class="card" id="aprovacao"><div class="card-cab"><h2>Aguardando a TI</h2><span class="muted">pedidos de programas com aprovação; sem decisão em 7 dias, expiram</span></div>
<div class="tabela"><table><thead><tr><th>Pedido</th><th>Quando</th><th>Usuário</th><th>Máquina</th><th>Nome</th><th>Programa</th><th>Ação</th><th>Expira em</th>{{if .Admin}}<th></th>{{end}}</tr></thead>
<tbody>{{range .Waiting}}<tr><td class="num">{{.ID}}</td><td>{{.When}}</td><td>{{template "ss-usuario" .}}</td><td><a href="/painel/maquinas/{{.MachineID}}"><code>{{.Short}}</code></a></td><td>{{.Name}}</td><td>{{.What}}</td><td>{{.Action}}</td><td>{{.Expires}}</td>
{{if $.Admin}}<td><div class="decisao"><form method="post" action="/painel/autoatendimento/pedidos/{{.ID}}/aprovar"><button type="submit">Aprovar</button></form>
<form method="post" action="/painel/autoatendimento/pedidos/{{.ID}}/recusar"><input type="text" name="motivo" maxlength="200" placeholder="motivo (o usuário vê)" aria-label="motivo da recusa do pedido {{.ID}}"><button class="perigo" type="submit">Recusar</button></form></div></td>{{end}}</tr>{{end}}</tbody></table></div>
{{if .WaitingHidden}}<p class="muted">e mais {{.WaitingHidden}} aguardando (os mais antigos, perto de expirar): eles aparecem aqui conforme os de cima são decididos.</p>{{end}}</div>{{end}}
<div class="card" id="sugestoes"><div class="card-cab"><h2>Sugestões de programa</h2><span class="muted">o que os usuários não acharam na loja; a resposta aparece para eles na Central de software</span></div>
{{if .Suggestions}}<div class="tabela"><table><thead><tr><th>Nº</th><th>Quando</th><th>Usuário</th><th>Máquina</th><th>Programa sugerido</th><th>Para que precisa</th><th>Situação</th>{{if .Admin}}<th>Resposta ao usuário</th>{{end}}</tr></thead>
<tbody>{{range .Suggestions}}<tr><td class="num">{{.ID}}</td><td>{{.When}}</td><td>{{template "ss-usuario" .}}</td><td>{{if .MachineID}}<a href="/painel/maquinas/{{.MachineID}}"><code>{{.Short}}</code></a><br><span class="muted">{{.Name}}</span>{{else}}—{{end}}</td>
<td><b>{{.Program}}</b></td><td class="texto-sugestao">{{if .Detail}}{{.Detail}}{{else}}<span class="muted">—</span>{{end}}</td><td><span class="job {{.Class}}">{{.Label}}</span>{{if .Note}}<br><span class="muted texto-sugestao">{{.Note}}</span>{{end}}</td>
{{if $.Admin}}<td>{{if .Open}}<form class="resposta-sugestao" method="post" action="/painel/autoatendimento/sugestoes/{{.ID}}/responder"><select name="resposta" aria-label="resposta à sugestão {{.ID}}">{{range $.Answers}}<option value="{{.Value}}">{{.Label}}</option>{{end}}</select>
<input type="text" name="nota" maxlength="400" placeholder="o que dizer ao usuário" title="Obrigatório na recusa: o usuário vê o motivo na Central" aria-label="resposta ao usuário da sugestão {{.ID}}" value="{{.Note}}"><button type="submit">Responder</button></form>{{else}}<span class="muted">{{.AnsweredBy}}, {{.AnsweredWhen}}</span>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>
{{if .SuggestionsHidden}}<p class="muted">e mais {{.SuggestionsHidden}} esperando a resposta (as mais antigas): elas aparecem aqui conforme as de cima recebem a resposta final.</p>{{end}}
{{else}}<p class="muted">Nenhuma sugestão. Na Central de software, o usuário que não acha um programa na Loja pode sugerir à TI.</p>{{end}}</div>
<div class="card" id="pedidos"><div class="card-cab"><h2>Pedidos{{if .Filter}} · {{range .KPIs}}{{if .Active}}{{.Label}}{{end}}{{end}}{{end}}</h2><span class="muted">{{.Shown}} de {{.Total}} nos últimos {{.Days}} dias{{if ge .Total 500}} (os 500 mais recentes){{end}}</span></div>
<form class="busca" method="get" action="/painel/autoatendimento#pedidos">{{range .Hidden}}<input type="hidden" name="{{.Value}}" value="{{.Label}}">{{end}}
<select name="situacao" aria-label="situação do pedido">{{range .Situations}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Usuário, nome, máquina ou programa" aria-label="buscar pedido">
<label>Por página <select name="por">{{range .Pers}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<button type="submit">Filtrar</button>{{if .HasFilter}} <a href="{{.ClearHref}}">Limpar</a>{{end}}</form>
{{if .Rows}}<div class="tabela"><table>
<thead><tr><th>Job</th><th>Quando</th><th>Usuário</th><th>Máquina</th><th>Nome</th><th>Pedido</th><th>Estado</th><th>Detalhe</th></tr></thead>
<tbody>{{range .Rows}}<tr><td class="num">{{.ID}}</td><td>{{.When}}</td><td>{{template "ss-usuario" .}}</td><td><a href="/painel/maquinas/{{.MachineID}}"><code>{{.Short}}</code></a></td><td>{{.Name}}</td>
<td>{{.What}}</td><td><span class="job {{.State}}">{{.StateLabel}}</span></td><td>{{.Detail}}</td></tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas"><span class="muted">{{.Range}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{else}}<p class="muted">Nenhum pedido{{if or .Filter .HasFilter}} com esse filtro{{end}} no período.</p>{{end}}</div>
<div class="duas-col">
<div class="card"><div class="card-cab"><h2>Mais pedidos</h2><span class="muted">programas, no período</span></div>
{{if .Top}}<div class="tabela"><table><thead><tr><th>Programa</th><th class="num">Pedidos</th></tr></thead>
<tbody>{{range .Top}}<tr><td>{{.Name}}</td><td class="num">{{.N}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhum programa pedido no período.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Recusas recentes</h2><span class="muted">da auditoria; o motivo completo está no log</span></div>
{{if .Refusals}}<div class="tabela"><table><thead><tr><th>Quando</th><th>Usuário</th><th>Máquina</th><th>Detalhe</th></tr></thead>
<tbody>{{range .Refusals}}<tr><td>{{.When}}</td><td>{{template "ss-usuario" .}}</td><td><a href="/painel/maquinas/{{.MachineID}}"><code>{{.Short}}</code></a></td><td>{{.Detail}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma recusa no período.</p>{{end}}</div>
</div>
{{template "fim"}}`))
