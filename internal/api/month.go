package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/tasantiago/patchd/internal/compliance"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	renew "github.com/tasantiago/patchd/internal/renewal"
	"github.com/tasantiago/patchd/internal/store"
)

// O mês em uma página (docs/relatorio-do-mes.md): o que foi atualizado, resolvido e protegido, em palavras de quem não é da TI, para imprimir.

const (
	monthURL  = "/painel/mes"
	monthsMax = 12 // para trás
	// maxMonthDown: os sistemas que mais ficaram fora do ar; o relatório cabe numa folha.
	maxMonthDown = 5
)

var monthNames = [...]string{"janeiro", "fevereiro", "março", "abril", "maio", "junho", "julho", "agosto", "setembro", "outubro", "novembro", "dezembro"}

func monthName(t time.Time) string {
	return fmt.Sprintf("%s de %d", monthNames[t.Month()-1], t.Year())
}

var (
	systemJobs  = []string{jobs.TypeUpdate, jobs.TypeWinUpdate, jobs.TypeMacUpdate}
	programJobs = []string{jobs.TypeThirdParty, jobs.TypeInstall}
	fixJobs     = []string{jobs.TypeQuickFix, jobs.TypeCleanup}
)

// monthNumbers: os números de um período.
type monthNumbers struct {
	In, Out                           int
	System, Programs, Failed, Updated int
	Fixes, Checks, Screens            int
	SelfPrograms, SelfFixes           int
	Asked, Solved                     int // pedidos de ajuda
	Bad                               int // com problema grave no fim do período
	BadKnown                          bool
	Forbidden, Baits, Missing         int
	Systems                           []monthOutage
}

// monthOutage: um sistema e quanto ele ficou fora do ar, sem a manutenção programada.
type monthOutage struct {
	Name string
	N    int
	Out  time.Duration
}

// systemsDown soma as quedas em [from, to): quem ficou mais tempo fora na frente.
func systemsDown(list []store.SystemOutage, from, to time.Time) (all []monthOutage) {
	for _, o := range list {
		start, end := o.Start, to
		if o.End != nil && o.End.Before(to) {
			end = *o.End
		}
		if start.Before(from) {
			start = from
		}
		if o.Planned || !end.After(start) {
			continue
		}
		i := slices.IndexFunc(all, func(t monthOutage) bool { return t.Name == o.Name })
		if i < 0 {
			i, all = len(all), append(all, monthOutage{Name: o.Name})
		}
		all[i].N, all[i].Out = all[i].N+1, all[i].Out+end.Sub(start)
	}
	slices.SortStableFunc(all, func(x, y monthOutage) int { return cmp.Compare(y.Out, x.Out) })
	return all
}

// monthCount junta os números de [from, to). bad: os com problema grave no fim dele, já contados.
func (a *api) monthCount(ctx context.Context, from, to time.Time) (m monthNumbers, err error) {
	in := func(t time.Time) bool { return !t.Before(from) && t.Before(to) }
	if m.In, m.Out, _, err = a.store.FleetMoves(ctx, from, to); err != nil {
		return m, err
	}
	tally, err := a.store.JobTallies(ctx, from, to)
	if err != nil {
		return m, err
	}
	for _, t := range tally {
		system, program := slices.Contains(systemJobs, t.Type), slices.Contains(programJobs, t.Type)
		switch {
		case t.State == jobs.StateFailed && (system || program):
			m.Failed += t.N
		case t.State != jobs.StateDone:
		case system:
			m.System += t.N
		case program:
			m.Programs += t.N
			if t.Self {
				m.SelfPrograms += t.N
			}
		case slices.Contains(fixJobs, t.Type) && t.Self:
			m.SelfFixes += t.N
		case slices.Contains(fixJobs, t.Type):
			m.Fixes += t.N
		case t.Type == jobs.TypeDiagnose:
			m.Checks += t.N
		case t.Type == jobs.TypeScreen:
			m.Screens += t.N
		}
	}
	if m.Updated, err = a.store.MachinesDone(ctx, slices.Concat(systemJobs, programJobs), from, to); err != nil {
		return m, err
	}
	if a.helpOn() {
		l, err := a.store.HelpTickets(ctx, store.HelpFilter{Limit: 50000})
		if err != nil {
			return m, err
		}
		for _, t := range l {
			m.Asked += boolInt(in(t.CreatedAt))
			m.Solved += boolInt(t.State == protocol.HelpDone && t.ClosedAt != nil && in(*t.ClosedAt))
		}
	}
	forb, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{Since: from})
	if err != nil {
		return m, err
	}
	for _, f := range forb {
		m.Forbidden += boolInt(!f.Allowed && in(f.FirstSeen))
	}
	baits, err := a.store.BaitHits(ctx, store.BaitFilter{Since: from, Limit: 10000})
	if err != nil {
		return m, err
	}
	for _, b := range baits {
		m.Baits += boolInt(in(b.ReceivedAt))
	}
	miss, err := a.store.MissingCases(ctx, store.MissingFilter{Limit: 5000})
	if err != nil {
		return m, err
	}
	for _, c := range miss {
		m.Missing += boolInt(in(c.OpenedAt))
	}
	fell, err := a.store.SystemOutages(ctx, from, 10000)
	if err != nil {
		return m, err
	}
	m.Systems = systemsDown(fell, from, to)
	return m, nil
}

type monthLine struct{ Label, Now, Before string }

type monthSection struct {
	Title string
	Lines []monthLine
	Note  string
}

type monthOption struct {
	Value, Label string
	Selected     bool
}

type monthView struct {
	pageBase
	Name, Before, Made string // "novembro de 2026", "outubro de 2026", "25/12/2026"
	Partial            string // até quando, no mês que ainda corre
	Months             []monthOption
	Lead               string
	Sections           []monthSection
	Down               []string
	NSystems           int
	Today              []string
}

// thousands: 12345 vira 12.345.
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "." + s[i:]
	}
	return s
}

// monthPage: GET /painel/mes (mes=2026-11).
func (a *api) monthPage(w http.ResponseWriter, r *http.Request) {
	v, err := a.monthData(r.Context(), r.URL.Query().Get("mes"))
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "montar o relatório do mês", err)
		return
	}
	v.pageBase = a.base(r, "Relatório do mês", "mes")
	a.render(w, r, http.StatusOK, "mes", v)
}

// monthData: o mês pedido; sem ele, o último que terminou.
func (a *api) monthData(ctx context.Context, asked string) (v monthView, err error) {
	loc := a.panelLocation()
	now := a.now().In(loc)
	this := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc)
	_, _, first, err := a.store.FleetMoves(ctx, now, now)
	if err != nil {
		return v, err
	}
	since := this // o mês em que o patchd começou aqui
	if !first.IsZero() {
		f := first.In(loc)
		since = time.Date(f.Year(), f.Month(), 1, 0, 0, 0, 0, loc)
	}
	from := this.AddDate(0, -1, 0)
	if from.Before(since) {
		from = this
	}
	for i := range monthsMax + 1 {
		t := this.AddDate(0, -i, 0)
		if t.Before(since) {
			break
		}
		if t.Format("2006-01") == asked {
			from = t
		}
		v.Months = append(v.Months, monthOption{Value: t.Format("2006-01"), Label: monthName(t)})
	}
	for i := range v.Months {
		v.Months[i].Selected = v.Months[i].Value == from.Format("2006-01")
	}
	to, prev := from.AddDate(0, 1, 0), from.AddDate(0, -1, 0)
	v.Name, v.Made = monthName(from), a.day(now)
	if to.After(now) {
		to, v.Partial = now, a.day(now)
	}
	cur, err := a.monthCount(ctx, from, to)
	if err != nil {
		return v, err
	}
	var old monthNumbers
	compare := !prev.Before(since)
	if compare {
		v.Before = monthName(prev)
		if old, err = a.monthCount(ctx, prev, from); err != nil {
			return v, err
		}
	}
	posture, err := a.fleetPosture(ctx)
	if err != nil {
		return v, err
	}
	if moments, _, start, ok, err := a.postureMoments(ctx, posture, []time.Time{from, to}); err != nil {
		return v, err
	} else if ok {
		old.Bad, old.BadKnown = moments[0].Bad, !from.Before(start)
		cur.Bad, cur.BadKnown = moments[1].Bad, !to.Before(start)
	}
	line := func(label string, n, before int) monthLine {
		l := monthLine{Label: label, Now: thousands(n), Before: "—"}
		if compare {
			l.Before = thousands(before)
		}
		return l
	}
	// O que nunca aconteceu nos dois meses não ocupa linha.
	some := func(lines ...monthLine) []monthLine {
		return slices.DeleteFunc(lines, func(l monthLine) bool { return l.Now == "0" && (l.Before == "0" || l.Before == "—") })
	}
	add := func(title, note string, lines []monthLine) {
		if len(lines) > 0 {
			v.Sections = append(v.Sections, monthSection{Title: title, Lines: lines, Note: note})
		}
	}
	add("Atualizações", "Cada instalação conta uma vez por computador, mesmo com várias correções juntas.", []monthLine{
		line("Computadores que receberam atualização", cur.Updated, old.Updated), line("Atualizações do sistema instaladas", cur.System, old.System),
		line("Programas instalados ou atualizados", cur.Programs, old.Programs), line("Instalações que falharam", cur.Failed, old.Failed)})
	add("Suporte", "", some(line("Problemas corrigidos de longe pela TI", cur.Fixes, old.Fixes), line("Problemas que a própria pessoa resolveu, pela Central", cur.SelfFixes, old.SelfFixes),
		line("Programas que a própria pessoa instalou, sem chamado", cur.SelfPrograms, old.SelfPrograms), line("Computadores examinados de longe", cur.Checks, old.Checks), line("Atendimentos vendo a tela da pessoa", cur.Screens, old.Screens),
		line("Pedidos de ajuda", cur.Asked, old.Asked), line("Pedidos de ajuda resolvidos", cur.Solved, old.Solved)))
	var bad []monthLine
	if cur.BadKnown {
		l := line("Computadores com problema grave de proteção, no fim do mês", cur.Bad, old.Bad)
		if !old.BadKnown {
			l.Before = "—"
		}
		bad = append(bad, l)
	}
	add("Proteção", "", append(bad, some(line("Programas não autorizados encontrados", cur.Forbidden, old.Forbidden), line("Suspeitas de sequestro de arquivos", cur.Baits, old.Baits), line("Computadores perdidos, roubados ou não localizados", cur.Missing, old.Missing))...))
	add("Computadores", "", some(line("Entraram no patchd", cur.In, old.In), line("Foram aposentados", cur.Out, old.Out)))

	systems, err := a.store.Systems(ctx)
	if err != nil {
		return v, err
	}
	v.NSystems = len(systems)
	for i, s := range cur.Systems {
		if i == maxMonthDown {
			v.Down = append(v.Down, "e mais "+count(len(cur.Systems)-i, "sistema", "sistemas"))
			break
		}
		v.Down = append(v.Down, fmt.Sprintf("%s: %s, %s fora do ar", s.Name, count(s.N, "queda", "quedas"), span(s.Out)))
	}
	return v, a.monthToday(ctx, &v, cur, len(posture))
}

// monthToday: a frase do alto e como o parque está hoje, com o que pede decisão.
func (a *api) monthToday(ctx context.Context, v *monthView, cur monthNumbers, total int) error {
	v.Lead = fmt.Sprintf("%s em %s", count(cur.Updated, "computador recebeu atualização", "computadores receberam atualização"), v.Name)
	if n := cur.Fixes + cur.SelfFixes; n > 0 {
		v.Lead += ", e " + count(n, "problema foi resolvido", "problemas foram resolvidos") + " sem ninguém ir até o computador"
	}
	v.Lead += "."
	say := func(format string, args ...any) { v.Today = append(v.Today, fmt.Sprintf(format, args...)) }
	say("%s no patchd.", count(total, "computador", "computadores"))
	if a.compliance != nil {
		f, err := a.compliance.Fleet(ctx)
		if err != nil { // o resto vale, e a página diz o que falta
			a.logger.Warn("relatório do mês: não deu para ler a conformidade", "error", err)
			say("Quantos estão com as correções em dia: não deu para ler agora.")
		} else if len(f.Machines) > 0 { // sem catálogo, o resto vale
			// Só entre os avaliados: quem não tem avaliação não está em dia nem atrasado.
			ok := f.Counts[string(compliance.StateOK)]
			if known := len(f.Machines) - f.Counts[string(compliance.StateUnknown)] - f.Counts[string(compliance.StateStale)]; known > 0 {
				say("%s com as correções em dia, de %s (%d%%).", thousands(ok), count(known, "avaliado", "avaliados"), ok*100/known)
			}
		}
	}
	rows, err := a.renewalRows(ctx)
	if err != nil {
		return err
	}
	n, ssd := map[renew.Verdict]int{}, 0
	for _, x := range rows {
		n[x.Verdict]++
		ssd += boolInt(slices.Contains(x.Parts, renew.PartSSD))
	}
	if k := n[renew.Replace]; k > 0 {
		say("%s a trocar: consertar não compensa.", count(k, "computador", "computadores"))
	}
	if ssd > 0 {
		say("%s a servir bem com a troca do disco por um SSD.", count(ssd, "computador volta", "computadores voltam"))
	}
	if k := n[renew.Idle]; k > 0 {
		say("%s há %d dias ou mais: talvez dê para reaproveitar.", count(k, "computador parado", "computadores parados"), renew.IdleDays)
	}
	return nil
}

func init() {
	template.Must(pages.New("mes").Parse(`{{template "topo" .}}<div class="visita mes">
<h1>Relatório da TI: {{.Name}}</h1>
<p class="muted">{{if .Partial}}O mês ainda corre: números até {{.Partial}}.{{else}}Feito em {{.Made}}.{{end}}<span class="so-tela"> Para o papel ou PDF: Ctrl+P (⌘P no Mac).</span></p>
<form class="busca so-tela" method="get" action="/painel/mes"><label for="mes-q" class="sr">Mês</label><select id="mes-q" name="mes">{{range .Months}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select><button type="submit">Ver</button></form>
<p class="mes-frase">{{.Lead}}</p>
<div class="card"><div class="tabela"><table><thead><tr><th><span class="sr">O quê</span></th><th class="num">No mês</th><th class="num">{{with .Before}}{{.}}{{else}}Mês anterior{{end}}</th></tr></thead>
{{range .Sections}}<tbody><tr><th scope="rowgroup" colspan="3"><h2>{{.Title}}</h2>{{with .Note}}<small class="muted">{{.}}</small>{{end}}</th></tr>{{range .Lines}}<tr><td>{{.Label}}</td><td class="num"><b>{{.Now}}</b></td><td class="num muted">{{.Before}}</td></tr>{{end}}</tbody>{{end}}</table></div></div>
{{if .NSystems}}<h2>Sistemas da instituição</h2>{{if .Down}}<ul>{{range .Down}}<li>{{.}}</li>{{end}}</ul>{{else}}<p>Nenhuma queda registrada.</p>{{end}}{{end}}
<h2>Hoje, {{.Made}}</h2><ul>{{range .Today}}<li>{{.}}</li>{{end}}</ul>
<p class="so-tela"><a href="/painel/renovacao">Qual trocar primeiro</a></p>
</div>{{template "fim" .}}`))
}
