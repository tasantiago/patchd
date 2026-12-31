package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/compliance"
	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/ui"
)

// O resumo do parque em tela e em planilha (docs/resumo.md): os números do /resumo do Telegram e, atrás de cada um, a lista de computadores para baixar.

const (
	summaryURL     = "/painel/resumo"
	summaryAll     = "tudo"    // todas as listas, uma aba por assunto
	summaryNumbers = "numeros" // só as contagens
	formatCSV      = "csv"
	formatXLSX     = "xlsx"
	xlsxType       = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	summaryTimeout = time.Minute
)

// summaryList: uma linha do resumo e o que ela conta.
type summaryList struct {
	Key, Label, Sub, Href, Kinds string
	N                            int
	Class                        string
	sheet                        export.Sheet
}

// Count: "2.582", como no Telegram.
func (l summaryList) Count() string { return thousands(l.N) }

type summaryGroup struct {
	Key, Title, Note string
	Lists            []summaryList
}

// summaryBase são as colunas que toda lista de computadores tem; as do assunto entram logo depois do tipo.
var summaryBase = []string{"Sistema", "Fabricante", "Modelo", "Número de série", "Tombo", "Prédio", "Andar", "Sala", "IP", "Usuário", "Último contato", "Dias sem contato", "Versão do agente", "ID no patchd"}

func undash(s string) string {
	if s == "—" {
		return ""
	}
	return s
}

// summary monta o resumo. unread: o que não deu para ler agora; o resto vale.
func (a *api) summary(ctx context.Context, admin bool) (groups []summaryGroup, unread []string, err error) {
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return nil, nil, err
	}
	now, loc := a.now(), a.panelLocation()
	byID := make(map[string]locatedEquip, len(fleet))
	for _, e := range fleet {
		byID[e.ID] = e
	}
	local := func(t time.Time) time.Time {
		if t.IsZero() {
			return t
		}
		return t.In(loc)
	}
	row := func(id, name string, extra ...any) []any {
		e, known := byID[id]
		if !known { // aposentado, ou chegou enquanto a página era montada
			e.ID, e.Name = id, name
		}
		out := append([]any{cmp.Or(e.Name, name, short(id)), e.Category}, extra...)
		var days any
		if known {
			days = max(int(now.Sub(e.LastSeen).Hours()/24), 0)
		}
		return append(out, e.OS, e.Manufacturer, e.Model, e.Serial, e.Asset.Tombo, texto.PlaceName(e.Loc.Building), e.Loc.Floor, texto.PlaceName(e.Loc.Room), undash(e.IP), e.userKey(),
			local(e.LastSeen), days, e.Agent, e.ID)
	}
	list := func(key, label, sub, href, class string, extra []string, rows [][]any) summaryList {
		slices.SortStableFunc(rows, func(x, y []any) int { return compareText(x[0].(string), y[0].(string)) })
		kinds := map[string]int{}
		for _, r := range rows {
			kinds[cmp.Or(r[1].(string), "Tipo não informado")]++
		}
		return summaryList{Key: key, Label: label, Sub: sub, Href: href, Class: class, N: len(rows), Kinds: kindsText(kinds),
			sheet: export.Sheet{Name: label, Header: slices.Concat([]string{"Computador", "Tipo"}, extra, summaryBase), Rows: rows}}
	}
	read := func(what string, err error) bool {
		if err != nil {
			a.logger.Warn("resumo incompleto", "op", what, "error", err)
			unread = append(unread, what)
		}
		return err == nil
	}
	machines := summaryGroup{Key: "parque", Title: "Computadores"}
	var all, online [][]any
	for _, e := range fleet {
		all = append(all, row(e.ID, ""))
		if e.Online {
			online = append(online, row(e.ID, ""))
		}
	}
	machines.Lists = []summaryList{list("todos", "Computadores com o agente", "o parque inteiro", "/painel/inventario", "", nil, all),
		list("com-contato", fmt.Sprintf("Com contato há até %d h", int(onlineWithin.Hours())), "", "/painel/inventario?status=online", "v-verde", nil, online)}
	groups = append(groups, machines)

	if a.compliance != nil {
		if f, err := a.compliance.Fleet(ctx); read("a situação das atualizações", err) {
			g := summaryGroup{Key: "atualizacoes", Title: "Atualizações"}
			if f.Evaluating > 0 || f.Refreshing > 0 {
				g.Note = "Avaliação em andamento: os números ainda podem mudar."
			}
			rows := map[compliance.State][][]any{}
			for _, m := range f.Machines {
				pending := any(nil)
				if m.Pending > 0 {
					pending = m.Pending
				}
				s := compliance.State(m.State)
				if s.Rank() >= len(compliance.States) {
					s = compliance.StateUnknown
				}
				rows[s] = append(rows[s], row(m.MachineID, m.Hostname, pending, m.PendingUnit, m.Exploited, strings.Join(m.Reasons, "; ")))
			}
			for _, x := range []struct {
				state             compliance.State
				key, label, class string
			}{{compliance.StateOK, "em-dia", "Em dia", "v-verde"}, {compliance.StateMissing, "com-pendencias", "Com pendências", "v-laranja"}, {compliance.StateReboot, "aguardando-reinicio", "Aguardando reinício", ""},
				{compliance.StateStale, "sem-dados-recentes", "Sem dados recentes", ""}, {compliance.StateUnknown, "sem-avaliacao", "Sem avaliação", ""}} {
				g.Lists = append(g.Lists, list(x.key, x.label, "", "/painel/parque?estado="+string(x.state), x.class, []string{"Pendentes", "O que se conta", "Já exploradas", "Motivo"}, rows[x.state]))
			}
			groups = append(groups, g)
		}
	}

	cov, err := a.coverageLately(ctx)
	if err != nil {
		return nil, nil, err
	}
	stalled := map[string][][]any{}
	for _, m := range cov.Stalled {
		g, sign := stalledTriage(m.Signs)
		seen := make([]string, len(m.Signs))
		for i, s := range m.Signs {
			seen[i] = signText(s, now)
		}
		r := row(m.ID, m.Name, g.Label, local(sign.At), strings.Join(seen, "; "), g.Advice)
		stalled[""], stalled[g.Key] = append(stalled[""], r), append(stalled[g.Key], r)
	}
	signHead := []string{"Indício", "Visto depois em", "Quem viu", "O que conferir"}
	g := summaryGroup{Key: "contato", Title: "Agente sem contato", Note: "Sem resposta há 24 h ou mais. Outra fonte viu o computador depois."}
	path := coveragePath + "?ver=" + covStalled
	g.Lists = append(g.Lists, list("sem-contato", "Agente sem contato", "todos os indícios", path+"#filtros", "v-laranja", signHead, stalled[""]))
	for _, s := range stalledGroups {
		if len(stalled[s.Key]) > 0 {
			g.Lists = append(g.Lists, list("sem-contato-"+s.Key, s.Label, "parte dos sem contato", path+"&sinal="+s.Key+"#filtros", "", signHead, stalled[s.Key]))
		}
	}
	groups = append(groups, g)

	g = summaryGroup{Key: "alertas", Title: "Alertas"}
	add := func(l summaryList) { g.Lists = append(g.Lists, l) }
	fp, err := a.fleetPosture(ctx)
	if err != nil {
		return nil, nil, err
	}
	var rows [][]any
	for _, m := range fp {
		if !m.Has || m.Worst != posture.Bad {
			continue
		}
		var what []string
		for _, r := range m.Results {
			if r.Level == posture.Bad {
				what = append(what, strings.TrimSuffix(r.Check.Label+": "+r.Detail, ": "))
			}
		}
		rows = append(rows, row(m.E.ID, m.E.Name, strings.Join(what, "; "), m.Bad, local(m.SeenAt)))
	}
	add(list("risco-grave", "Com risco grave", "segurança do dispositivo", "/painel/seguranca", "v-vermelho", []string{"Riscos graves", "Quantos", "Visto em"}, rows))

	avs, err := a.store.AntivirusAlerts(ctx, store.AntivirusFilter{Open: true, Limit: math.MaxInt32})
	if err != nil {
		return nil, nil, err
	}
	rows = nil
	for _, x := range avs {
		rows = append(rows, row(x.MachineID, "", antivirusKindLabel(x.Kind), x.Detail, local(x.Since), local(x.SeenAt), x.AckBy, x.AckNote))
	}
	add(list("sem-antivirus", "Sem antivírus", "os serviços cadastrados não estão rodando", antivirusURL, "v-vermelho", []string{"Situação", "O que se viu", "Desde", "Última leitura", "Reconhecido por", "Nota"}, rows))

	miss, err := a.store.MissingCases(ctx, store.MissingFilter{Open: true, Limit: 5000})
	if err != nil {
		return nil, nil, err
	}
	rows = nil
	for _, m := range miss {
		rows = append(rows, row(m.MachineID, "", missingLabel(m.Kind), local(m.OpenedAt), m.OpenedBy))
	}
	add(list("desaparecidos", "Desaparecidos", "caso aberto", "/painel/desaparecidos", "v-vermelho", []string{"Caso", "Aberto em", "Aberto por"}, rows))

	forb, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{})
	if err != nil {
		return nil, nil, err
	}
	rows = nil
	programs, names, order := map[string][]string{}, map[string]string{}, []string(nil)
	for _, f := range forb {
		if f.Allowed {
			continue
		}
		if _, ok := names[f.MachineID]; !ok {
			names[f.MachineID], order = f.Hostname, append(order, f.MachineID)
		}
		programs[f.MachineID] = append(programs[f.MachineID], strings.TrimSpace(f.Software.Name+" "+f.Software.Version))
	}
	for _, id := range order {
		rows = append(rows, row(id, names[id], strings.Join(programs[id], "; ")))
	}
	add(list("nao-autorizados", "Com programa não autorizado", "", "/painel/inventario/nao-autorizados", "v-laranja", []string{"Programas"}, rows))

	perf, err := a.store.PerfAlerts(ctx, store.PerfAlertFilter{OpenOnly: true, Limit: math.MaxInt32})
	if err != nil {
		return nil, nil, err
	}
	rows = nil
	for _, p := range perf {
		rows = append(rows, row(p.MachineID, "", metricLabel(p.Metric, p.Target), metricValue(p.Metric, p.Last), metricValue(p.Metric, p.Peak), local(p.OpenedAt), p.AckBy))
	}
	add(list("desempenho", "Alertas de desempenho", "um computador pode ter mais de um", "/painel/alertas", "v-laranja", []string{"Medida", "Agora", "Pior", "Desde", "Reconhecido por"}, rows))

	fails, err := a.store.SourceFailures(ctx, "")
	if err != nil {
		return nil, nil, err
	}
	rows = nil
	for i, last := 0, ""; i < len(fails); i++ { // em ordem de computador
		f := fails[i]
		if auxSource(f.Source) {
			continue
		}
		text := sourceLabel(f.Source) + ": " + cmp.Or(f.Error, "sem detalhe")
		if f.MachineID == last {
			r := rows[len(rows)-1]
			r[2] = r[2].(string) + "; " + text
			continue
		}
		last = f.MachineID
		var ok time.Time
		if f.LastOK != nil {
			ok = *f.LastOK
		}
		rows = append(rows, row(f.MachineID, f.Hostname, text, local(f.ScannedAt), local(ok)))
	}
	add(list("erro-na-busca", "Falha na busca de atualizações", "", patchSourcesHref, "v-laranja", []string{"Erro", "Última busca", "Última que deu certo"}, rows))

	rows = nil
	recs, _, _ := a.recoveryRows(cov.Recovery, now)
	for _, x := range recs {
		if x.Needs {
			rows = append(rows, row(x.ID, x.Name, x.What, x.Why, x.State, x.Times))
		}
	}
	add(list("agente-parou", "Agente precisa de intervenção", "", coveragePath+"?ver="+covRecovery+"#recuperacao", "v-laranja", []string{"O que houve", "Por quê", "Situação", "Vezes em 7 dias"}, rows))

	rows = nil
	for _, c := range cov.Central {
		rows = append(rows, row(c.MachineID, c.Hostname, local(c.Since), c.Reason))
	}
	add(list("sem-central", "Sem a Central de software", "", coveragePath+"?ver="+covCentral+"#sem-central", "", []string{"Sumiu em", "O que o Windows disse"}, rows))

	if admin { // o cartão com quem foi recusado também é só de quem administra
		refused, err := a.store.RefusedEnrollments(ctx)
		if err != nil {
			return nil, nil, err
		}
		rows = nil
		for _, r := range refused {
			if now.Sub(r.LastAt) < refusedRecent {
				from := r.Address
				if r.ViaRelay {
					from = "pelo relé"
				}
				rows = append(rows, []any{refusedLabel(r), "", refusedWhy(r.Reason), refusedSystem(r.OSFamily), from, r.Tries, local(r.FirstAt), local(r.LastAt), r.AgentVersion})
			}
		}
		l := list("registro-recusado", "Com registro recusado", "últimos 7 dias", agentTab+"#recusados", "v-laranja", nil, rows)
		l.Kinds, l.sheet.Header = "", []string{"Computador", "Tipo", "Motivo", "Sistema", "De onde", "Tentativas", "Primeira", "Última", "Versão do agente"}
		add(l)
	}

	rows = nil
	for _, m := range cov.Missing {
		if !m.Counts() {
			continue
		}
		seen, last := make([]string, len(m.Signs)), time.Time{}
		for i, s := range m.Signs {
			seen[i] = signText(s, now)
			if s.At.After(last) {
				last = s.At
			}
		}
		if len(seen) == 0 {
			seen = []string{"só está na lista"}
		}
		var used time.Time
		if m.Item != nil && m.Item.LastUsed != nil {
			used = *m.Item.LastUsed
		}
		rows = append(rows, []any{cmp.Or(m.Name, "(sem nome)"), "", m.System, m.IP, strings.Join(seen, "; "), local(last), used})
	}
	l := list("sem-agente", "Sem o agente", "", coveragePath+"?ver="+covMissing+"#faltam", "v-laranja", nil, rows)
	l.Kinds, l.sheet.Header = "", []string{"Computador", "Tipo", "Sistema", "IP", "Quem viu", "Visto em", "Último uso na lista"}
	add(l)

	ended, err := a.store.JobsEnded(ctx, []string{jobs.StateFailed, jobs.StateRejected}, now.Add(-24*time.Hour), now.Add(time.Minute))
	if err != nil {
		return nil, nil, err
	}
	rows = nil
	for _, j := range ended {
		rows = append(rows, row(j.MachineID, "", typeLabel(j.Type), stateLabel(j.State), jobDetail(j.Type, j.Detail, admin), local(*j.FinishedAt), j.CreatedBy, int(j.ID)))
	}
	add(list("tarefas-com-falha", "Tarefas com falha em 24 h", "um computador pode ter mais de uma", "/painel/jobs", "v-laranja", []string{"Tarefa", "Resultado", "Detalhe", "Terminou em", "Pedida por", "Número"}, rows))
	return append(groups, g), unread, nil
}

// kindsText: "410 Desktop · 200 Notebook", do maior para o menor.
func kindsText(kinds map[string]int) string {
	keys := make([]string, 0, len(kinds))
	for k := range kinds {
		keys = append(keys, k)
	}
	slices.SortFunc(keys, func(x, y string) int { return cmp.Or(kinds[y]-kinds[x], cmp.Compare(x, y)) })
	for i, k := range keys {
		keys[i] = thousands(kinds[k]) + " " + k
	}
	return strings.Join(keys, " · ")
}

// numbersSheet: as contagens, uma por linha, com a hora: a planilha guardada diz de quando é.
func numbersSheet(groups []summaryGroup, at time.Time) export.Sheet {
	s := export.Sheet{Name: "Resumo", Header: []string{"Assunto", "Item", "Quantidade", "Tipos", "Em"}}
	for _, g := range groups {
		for _, l := range g.Lists {
			s.Rows = append(s.Rows, []any{g.Title, l.Label, l.N, l.Kinds, at})
		}
	}
	return s
}

type fleetReportView struct {
	pageBase
	At, Unread string
	Groups     []summaryGroup
}

// fleetReportPage: GET /painel/resumo.
func (a *api) fleetReportPage(w http.ResponseWriter, r *http.Request) {
	v := fleetReportView{pageBase: a.base(r, "Resumo e planilhas", "resumo"), At: a.now().In(a.panelLocation()).Format("02/01/2006 15:04")}
	ctx, cancel := context.WithTimeout(r.Context(), summaryTimeout)
	defer cancel()
	groups, unread, err := a.summary(ctx, v.Admin)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "montar o resumo", err)
		return
	}
	v.Groups, v.Unread = groups, strings.Join(unread, "; ")
	a.render(w, r, http.StatusOK, "resumo", v)
}

// fleetReportFile: GET /painel/resumo/{lista}/{formato}.
func (a *api) fleetReportFile(w http.ResponseWriter, r *http.Request) {
	key, format := r.PathValue("lista"), r.PathValue("formato")
	if format != formatCSV && format != formatXLSX || key == summaryAll && format == formatCSV {
		http.NotFound(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), summaryTimeout)
	defer cancel()
	s, _ := SessionFrom(r.Context())
	groups, unread, err := a.summary(ctx, s.Role == panel.RoleAdmin)
	if a.canceled(r, err) {
		return
	}
	if err == nil && len(unread) > 0 && (key == summaryAll || key == summaryNumbers) {
		err = errors.New("resumo incompleto: " + strings.Join(unread, "; ")) // um arquivo sem uma parte passaria por completo
	}
	if err != nil {
		a.internalError(w, r, "montar o resumo", err)
		return
	}
	now := a.now().In(a.panelLocation())
	var sheets []export.Sheet
	if key == summaryAll || key == summaryNumbers {
		sheets = append(sheets, numbersSheet(groups, now))
	}
	for _, g := range groups {
		for _, l := range g.Lists {
			// As partes do "sem contato" já estão na aba dele, na coluna Indício.
			if l.Key == key || key == summaryAll && l.N > 0 && !strings.HasPrefix(l.Key, "sem-contato-") {
				sheets = append(sheets, l.sheet)
			}
		}
	}
	if len(sheets) == 0 {
		http.NotFound(w, r)
		return
	}
	n := 0
	for _, x := range sheets {
		n += len(x.Rows)
	}
	name := "patchd-" + key + "-" + now.Format("20060102-1504") + "." + format
	if format == formatCSV {
		a.sendCSV(w, r, name, n, func(b *bytes.Buffer) error { return export.SheetCSV(b, sheets[0]) })
		return
	}
	a.sendFile(w, r, name, "Excel", "exportar.xlsx", xlsxType, n, func(b *bytes.Buffer) error { return export.Workbook(b, sheets) })
}

func init() {
	template.Must(pages.New("resumo").Parse(`{{template "topo" .}}
<header class="ux-hero rel-topo">
<div><span class="ux-eyebrow">Visão geral · {{.At}}</span><h1>Resumo e planilhas</h1>
<p>Os mesmos indicadores do <code>/resumo</code> do Telegram. Selecione um assunto para investigar ou baixe a lista em Excel ou CSV.</p></div>
{{if not .Unread}}<a class="btn" href="/painel/resumo/tudo/xlsx">` + icPlanilha + ` Baixar tudo em Excel</a>{{end}}
</header>
{{with .Unread}}<p class="aviso erro" role="status"><strong>Resumo parcial.</strong> Não deu para ler agora: {{.}}. As demais listas continuam disponíveis.</p>{{end}}
<div class="rel-barra">
<nav aria-label="Assuntos do resumo">{{range .Groups}}<a href="#resumo-{{.Key}}">{{.Title}}</a>{{end}}</nav>
<a href="/painel/mes">Relatório do mês ›</a>
</div>
<div class="rel-colunas">
<div>{{range .Groups}}{{if ne .Key "alertas"}}{{template "resumo-grupo" .}}{{end}}{{end}}
{{if not .Unread}}<div class="rel-totais"><strong>Só os números</strong><span class="rel-formatos">
<a href="/painel/resumo/numeros/xlsx" aria-label="Só os números, em Excel">Excel</a>
<a href="/painel/resumo/numeros/csv" aria-label="Só os números, em CSV">CSV</a></span></div>{{end}}
</div>
<div>{{range .Groups}}{{if eq .Key "alertas"}}{{template "resumo-grupo" .}}{{end}}{{end}}</div>
</div>
{{template "fim" .}}
{{define "resumo-grupo"}}
<section class="rel-grupo" id="resumo-{{.Key}}">
<h2><span class="painel-simbolo">{{if eq .Key "parque"}}` + ui.IcFrota + `{{else if eq .Key "atualizacoes"}}` + ui.IcAtualizar + `{{else if eq .Key "contato"}}` + ui.IcAoVivo + `{{else}}` + ui.IcAlertas + `{{end}}</span>{{.Title}}</h2>
{{with .Note}}<p class="muted">{{.}}</p>{{end}}
<ul>{{range .Lists}}<li>
<a class="rel-item" href="{{.Href}}"><b class="{{cor .Class .N}}">{{.Count}}</b>
<span>{{.Label}}{{if or .Sub .Kinds}}<small class="muted">{{.Sub}}{{if and .Sub .Kinds}} · {{end}}{{.Kinds}}</small>{{end}}</span></a>
{{if .N}}<span class="rel-formatos">
<a href="/painel/resumo/{{.Key}}/xlsx" aria-label="{{.Label}}, em Excel">Excel</a>
<a href="/painel/resumo/{{.Key}}/csv" aria-label="{{.Label}}, em CSV">CSV</a>
</span>{{else}}<small class="muted rel-zero">nada a baixar</small>{{end}}
</li>{{end}}</ul>
</section>{{end}}`))
}
