package api

import (
	"bytes"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Os números do atendimento (docs/pedir-ajuda.md): para dizer onde falta gente e o que vale resolver
// de vez. Quem é da TI aparece por nome só para o admin.

const (
	helpNumbersMax    = 20000 // pedidos lidos por período
	helpNumbersPlaces = 12
	helpNumbersDays   = 30
)

var helpNumbersPeriods = []int{7, 30, 90, 365}

type helpNumbersRow struct {
	Label, Resolve string
	N, Pct         int
	Resolved       int
	N2, Returned   int
}

type helpNumbersTable struct {
	Head string
	Rows []helpNumbersRow
	More int
}

type helpNumbersView struct {
	pageBase
	Periods  []programTab
	Days     int
	S        helpdesk.Stats
	Before   string // quanto chegou no período anterior
	Clipped  bool
	Take     string
	InHour   int
	Resolve  string
	N1Pct    int
	BackPct  int
	GoodPct  int // gostaram, entre os que avaliaram
	Peak     string
	PeakPct  int
	Cats     helpNumbersTable
	Places   helpNumbersTable
	Agents   helpNumbersTable
	Hours    []dashboardBar
	Weekdays []dashboardBar
	CSVHref  string
	// FixAsked: as correções que as pessoas pediram sozinhas; FixAlone: as que não viraram pedido.
	FixAsked, FixAlone int
}

// helpPeriod: os pedidos abertos nos últimos dias, com o encaminhado ao N2 e o "não resolveu" de cada um.
func (a *api) helpPeriod(r *http.Request) (days int, list []helpdesk.Ticket, evs []helpdesk.Event, where map[string]equip, err error) {
	days = helpNumbersDays
	for _, d := range helpNumbersPeriods {
		if r.URL.Query().Get("dias") == strconv.Itoa(d) {
			days = d
		}
	}
	ctx := r.Context()
	since := a.now().AddDate(0, 0, -days)
	if list, err = a.store.HelpTickets(ctx, store.HelpFilter{Since: since, Limit: helpNumbersMax}); err != nil {
		return
	}
	if evs, err = a.store.HelpEventsOf(ctx, []string{helpdesk.Escalate, helpdesk.Unsolved}, since, 4*helpNumbersMax); err != nil {
		return
	}
	where, err = a.equipByID(ctx)
	return
}

func helpPlace(where map[string]equip) func(helpdesk.Ticket) string {
	return func(t helpdesk.Ticket) string {
		if e, ok := where[t.MachineID]; ok {
			return placeOf(e)
		}
		return ""
	}
}

func helpNumbersRows(l []helpdesk.StatRow, total int, label func(string) string) []helpNumbersRow {
	out := make([]helpNumbersRow, len(l))
	for i, s := range l {
		out[i] = helpNumbersRow{Label: label(s.Key), N: s.N, Pct: helpdesk.Percent(s.N, total), Resolved: s.Resolved, N2: s.N2, Returned: s.Returned, Resolve: "—"}
		if s.Resolved > 0 {
			out[i].Resolve = span(s.ToResolve)
		}
	}
	return out
}

// helpNumbersPage: GET /painel/atendimento/numeros?dias=7|30|90|365.
func (a *api) helpNumbersPage(w http.ResponseWriter, r *http.Request) {
	days, list, evs, where, err := a.helpPeriod(r)
	before := 0
	if err == nil {
		before, err = a.helpBefore(r.Context(), days)
	}
	if err != nil {
		a.internalError(w, r, "ler os números do atendimento", err)
		return
	}
	asked, alone, err := a.selfFixNumbers(r.Context(), a.now().AddDate(0, 0, -days), list)
	if err != nil {
		a.internalError(w, r, "ler as correções que as pessoas pediram", err)
		return
	}
	s := helpdesk.Summarize(list, evs, helpPlace(where), a.panelLocation())
	v := helpNumbersView{pageBase: a.base(r, "Números do atendimento", "atendimento"), Days: days, S: s, Clipped: len(list) == helpNumbersMax, Take: "—", Resolve: "—",
		InHour: helpdesk.Percent(s.TakenInHour, s.N-s.Phone), N1Pct: helpdesk.Percent(s.N-s.N2, s.N), BackPct: helpdesk.Percent(s.Returned, s.N), GoodPct: helpdesk.Percent(s.Good, s.Rated),
		CSVHref: "/painel/atendimento/numeros.csv?dias=" + strconv.Itoa(days), FixAsked: asked, FixAlone: alone}
	for _, d := range helpNumbersPeriods {
		label := fmt.Sprintf("%d dias", d)
		if d == 365 {
			label = "1 ano"
		}
		v.Periods = append(v.Periods, programTab{Label: label, Href: "/painel/atendimento/numeros?dias=" + strconv.Itoa(d), Count: -1, Active: d == days})
	}
	switch d := s.N - before; {
	case before == 0:
	case d > 0:
		v.Before = fmt.Sprintf("%d a mais que no período anterior", d)
	case d < 0:
		v.Before = fmt.Sprintf("%d a menos que no período anterior", -d)
	default:
		v.Before = "o mesmo que no período anterior"
	}
	if s.Taken > 0 {
		v.Take = span(s.ToTake)
	}
	if s.Resolved > 0 {
		v.Resolve = span(s.ToResolve)
	}
	v.Cats = helpNumbersTable{Head: "Assunto", Rows: helpNumbersRows(s.Categories, s.N, protocol.HelpCategoryLabel)}
	same := func(k string) string { return k }
	v.Places = helpNumbersTable{Head: "Lugar", Rows: helpNumbersRows(s.Places, s.N, same)}
	if n := len(v.Places.Rows) - helpNumbersPlaces; n > 0 {
		v.Places.Rows, v.Places.More = v.Places.Rows[:helpNumbersPlaces], n
	}
	if v.Admin {
		v.Agents = helpNumbersTable{Head: "Quem", Rows: helpNumbersRows(s.Agents, s.Resolved, same)}
	}
	if from, to, n := s.Peak(); n > 0 {
		v.Peak, v.PeakPct = fmt.Sprintf("das %d h às %d h", from, to), helpdesk.Percent(n, s.N)
	}
	for h, n := range s.Hours {
		if n > 0 {
			v.Hours = append(v.Hours, dashboardBar{Label: fmt.Sprintf("%d h", h), N: n, Pct: helpdesk.Percent(n, s.N), Color: "sistema"})
		}
	}
	for _, d := range []time.Weekday{1, 2, 3, 4, 5, 6, 0} {
		if n := s.Weekdays[d]; n > 0 || d != 0 && d != 6 {
			v.Weekdays = append(v.Weekdays, dashboardBar{Label: weekdayNames[d], N: n, Pct: helpdesk.Percent(n, s.N), Color: "sistema"})
		}
	}
	a.render(w, r, http.StatusOK, "atendimento-numeros", v)
}

// helpBefore: quantos pedidos chegaram no período de mesmo tamanho logo antes.
func (a *api) helpBefore(ctx context.Context, days int) (int, error) {
	l, err := a.store.HelpTickets(ctx, store.HelpFilter{Since: a.now().AddDate(0, 0, -2*days), Limit: 2 * helpNumbersMax})
	n, cut := 0, a.now().AddDate(0, 0, -days)
	for _, t := range l {
		if t.CreatedAt.Before(cut) {
			n++
		}
	}
	return n, err
}

// helpNumbersCSV: GET /painel/atendimento/numeros.csv?dias=. Uma linha por pedido, sem o texto e sem
// quem pediu: é para planilha, e o arquivo sai do patchd.
func (a *api) helpNumbersCSV(w http.ResponseWriter, r *http.Request) {
	days, list, evs, where, err := a.helpPeriod(r)
	if err != nil {
		a.internalError(w, r, "ler os números do atendimento", err)
		return
	}
	up, back := map[int64]bool{}, map[int64]bool{}
	for _, e := range evs {
		if e.Kind == helpdesk.Escalate {
			up[e.TicketID] = true
		} else {
			back[e.TicketID] = true
		}
	}
	sess, _ := SessionFrom(r.Context())
	admin := sess.Role == panel.RoleAdmin
	place := helpPlace(where)
	header := []string{"pedido", "aberto_utc", "assunto", "situacao", "nivel", "passou_pelo_n2", "nao_resolveu", "minutos_ate_assumir", "minutos_ate_encerrar", "computador", "lugar", "por_telefone", "avaliacao"}
	if admin {
		header = append(header, "encerrado_por")
	}
	minutes := func(from time.Time, to *time.Time) string {
		if to == nil {
			return ""
		}
		return strconv.Itoa(int(max(to.Sub(from), 0).Minutes()))
	}
	rows := make([][]string, 0, len(list))
	for _, t := range list {
		row := []string{strconv.FormatInt(t.ID, 10), t.CreatedAt.UTC().Format("2006-01-02 15:04:05"), protocol.HelpCategoryLabel(t.Category), helpdesk.StateLabel(t.State), "N" + strconv.Itoa(t.Level),
			yesNo(up[t.ID] || t.Level == 2), yesNo(back[t.ID]), minutes(t.CreatedAt, t.AssignedAt), minutes(t.CreatedAt, t.ClosedAt), where[t.MachineID].Name, place(t), yesNo(t.OpenedBy != ""), t.Rating}
		if admin {
			row = append(row, t.ClosedBy)
		}
		rows = append(rows, row)
	}
	name := fmt.Sprintf("patchd-atendimento-%ddias-%s.csv", days, a.now().UTC().Format("20060102-1504"))
	a.sendCSV(w, r, name, len(rows), func(b *bytes.Buffer) error { return export.Table(b, header, rows) })
}

var _ = template.Must(pages.New("atendimento-numeros").Parse(`{{define "atendimento-recorte"}}<div class="tabela"><table><thead><tr><th>{{.Head}}</th><th class="num">Pedidos</th><th class="num">Resolvidos</th><th class="num">Até resolver</th><th class="num">Foram ao N2</th><th class="num">Não resolveu</th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.Label}}</td><td class="num">{{.N}} <small class="muted">{{.Pct}}%</small></td><td class="num">{{.Resolved}}</td><td class="num nowrap">{{.Resolve}}</td><td class="num">{{.N2}}</td><td class="num">{{.Returned}}</td></tr>{{end}}</tbody></table></div>{{end}}
{{template "topo" .}}
<h1>Números do atendimento</h1>
<p class="muted">Os pedidos de ajuda abertos no período. Os tempos são os do meio (metade levou menos, metade levou mais) e contam as horas corridas, com noite e fim de semana. <a href="/painel/atendimento">Pedidos de ajuda</a></p>
<nav class="abas" aria-label="período">{{range .Periods}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
{{if .Clipped}}<p class="aviso atencao">Muitos pedidos no período: a conta é dos mais novos. Escolha um período menor.</p>{{end}}
{{if .FixAsked}}<p class="aviso ok">Pela Central, as pessoas tentaram resolver sozinhas {{.FixAsked}} vez(es); em {{.FixAlone}}, não precisaram abrir pedido nas 24 horas seguintes.</p>{{end}}
{{if .S.N}}<ul class="kpis"><li><span class="kpi"><span class="kpi-rot">Pedidos</span><span class="kpi-val">{{.S.N}}</span>{{if .Before}}<span class="kpi-sub">{{.Before}}</span>{{end}}{{if .S.Phone}}<span class="kpi-sub">{{.S.Phone}} por telefone</span>{{end}}</span></li>
<li><span class="kpi"><span class="kpi-rot">Até alguém assumir</span><span class="kpi-val">{{.Take}}</span><span class="kpi-sub">{{.InHour}}% dos pedidos em até uma hora</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Até resolver</span><span class="kpi-val">{{.Resolve}}</span><span class="kpi-sub">{{.S.Resolved}} resolvidos, {{.S.Open}} abertos{{if .S.Canceled}}, {{.S.Canceled}} encerrados pela pessoa{{end}}</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Ficaram no N1</span><span class="kpi-val">{{.N1Pct}}%</span><span class="kpi-sub">{{.S.Returned}} voltaram com “não resolveu” ({{.BackPct}}%)</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Gostaram do atendimento</span><span class="kpi-val">{{if .S.Rated}}{{.GoodPct}}%</span><span class="kpi-sub">{{.S.Good}} de {{.S.Rated}} que responderam</span>{{else}}—</span><span class="kpi-sub">ninguém avaliou ainda</span>{{end}}</span></li></ul>
<div class="card"><div class="card-cab"><h2>De quê</h2><a href="{{.CSVHref}}">baixar CSV</a></div>{{template "atendimento-recorte" .Cats}}</div>
{{if .Places.Rows}}<div class="card"><div class="card-cab"><h2>De onde</h2><span class="muted">o prédio do patrimônio, ou a rede</span></div>{{template "atendimento-recorte" .Places}}{{if .Places.More}}<p class="muted">E mais {{.Places.More}} lugar(es), no CSV.</p>{{end}}</div>{{end}}
<div class="card"><div class="card-cab"><h2>Quando chegam</h2>{{if .Peak}}<span class="muted">o pico é {{.Peak}}: {{.PeakPct}}% dos pedidos</span>{{end}}</div><div class="aovivo-grade"><section>{{template "dashboard-barras" .Hours}}</section><section>{{template "dashboard-barras" .Weekdays}}</section></div></div>
{{if .Agents.Rows}}<div class="card"><div class="card-cab"><h2>Quem resolveu</h2><span class="muted">só o administrador vê</span></div>{{template "atendimento-recorte" .Agents}}<p class="muted">Quem fica com os casos difíceis resolve menos e demora mais: use para dividir o trabalho, não para comparar pessoas.</p></div>{{end}}
{{else}}<p class="vazio"><strong>Nenhum pedido no período</strong>Escolha um período maior.</p>{{end}}
{{template "fim"}}`))
