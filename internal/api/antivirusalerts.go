package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Alertas › Antivírus (docs/antivirus-servicos.md): os computadores em que os serviços do antivírus, cadastrados em Shield › Política, não estão rodando.

const (
	antivirusURL    = "/painel/alertas/antivirus"
	antivirusPolicy = "/painel/shield?aba=politica"
	antivirusEvery  = 5 * time.Minute
	// antivirusConfirm: o computador que acabou de ligar ainda não subiu os serviços. O alerta só abre com uma leitura que confirme, depois disso.
	antivirusConfirm = 30 * time.Minute
	antivirusRunMax  = 2 * time.Minute
	// Quase todos sem os serviços: é o nome cadastrado que está errado, e não o parque.
	antivirusSuspectMin = 20
	antivirusSuspectPct = 80
)

// antivirusPrograms: pedaços do nome com que o programa aparece no inventário. Só separam "parado" de "não instalado"; quem decide se há alerta são
// os serviços cadastrados.
var antivirusPrograms = []string{"trend micro", "apex one", "officescan", "deep security agent", "kaspersky", "symantec endpoint", "sophos", "eset endpoint", "eset security", "bitdefender",
	"mcafee", "trellix", "crowdstrike", "sentinelone", "sentinel agent", "cortex xdr", "withsecure", "f-secure", "malwarebytes", "clamav"}

// antivirusCheck é uma conferência do parque inteiro.
type antivirusCheck struct {
	Policy             shield.AntivirusServices
	Failing            []antivirusMiss
	Fine, Out          []string // com todos rodando; e fora da conferência (nada cadastrado para o sistema, ou com exceção no Shield)
	Unread, NoList     int      // sem leitura que valha; sem serviço cadastrado para o sistema
	Excused            int
	UnlistedByPlatform map[string]int
}

type antivirusMiss struct {
	MachineID, Family string
	Required, Missing []string
	At                time.Time
}

func (c antivirusCheck) configured() bool {
	return len(c.Policy.Windows)+len(c.Policy.Linux)+len(c.Policy.MacOS) > 0
}

// suspect: o defeito parece ser do cadastro.
func (c antivirusCheck) suspect() bool {
	n := len(c.Failing)
	return n >= antivirusSuspectMin && n*100 >= antivirusSuspectPct*(n+len(c.Fine))
}

func (a *api) checkAntivirus(ctx context.Context) (antivirusCheck, error) {
	c := antivirusCheck{UnlistedByPlatform: map[string]int{}}
	pol, _, err := a.shieldPolicy(ctx)
	if err != nil {
		return c, err
	}
	c.Policy = pol.AntivirusServices
	now := a.now()
	excused := map[string]bool{}
	if db, ok := a.shieldDB(); ok {
		l, err := db.ShieldExceptions(ctx, false, now)
		if err != nil {
			return c, err
		}
		for _, e := range l {
			if e.Criterion == shield.CritAntivirus {
				excused[e.MachineID] = true
			}
		}
	}
	list, err := a.store.ServiceReadings(ctx)
	if err != nil {
		return c, err
	}
	for _, r := range list {
		required, missing, known := c.Policy.Check(r.Services, r.At, now)
		switch {
		case excused[r.MachineID]:
			c.Out = append(c.Out, r.MachineID)
			c.Excused++
		case !known:
			c.Unread++
		case len(required) == 0:
			c.Out = append(c.Out, r.MachineID)
			c.NoList++
			c.UnlistedByPlatform[r.Services.Family]++
		case len(missing) == 0:
			c.Fine = append(c.Fine, r.MachineID)
		default:
			c.Failing = append(c.Failing, antivirusMiss{r.MachineID, r.Services.Family, required, missing, *r.At})
		}
	}
	return c, nil
}

// antivirusSigns: o que mostra que o antivírus está no computador, mesmo sem os serviços.
type antivirusSigns struct {
	Windows []protocol.PostureAV // o que a Central de Segurança do Windows lista
	Trend   bool                 // a Trend informa o agente de proteção
	Program string               // do inventário
}

// judge separa o parado do não instalado, e diz por quê.
func (m antivirusMiss) judge(s antivirusSigns) (kind, detail string) {
	var signs []string
	for _, p := range s.Windows {
		if !strings.Contains(p.Name, "Defender") || slices.ContainsFunc(m.Required, func(n string) bool { return strings.EqualFold(n, "WinDefend") }) {
			state := "desligado"
			if p.Active != nil && *p.Active {
				state = "ativo"
			}
			signs = append(signs, "o Windows mostra "+p.Name+", "+state)
		}
	}
	if s.Trend {
		signs = append(signs, "a Trend mostra o agente de proteção")
	}
	if s.Program != "" {
		signs = append(signs, "o inventário tem "+s.Program)
	}
	running := len(m.Required) - len(m.Missing)
	detail = "Fora de execução: " + strings.Join(m.Missing, ", ")
	if len(m.Required) > 1 {
		detail += fmt.Sprintf(" (%d de %d rodando)", running, len(m.Required))
	}
	if len(signs) == 0 && running == 0 {
		detail += ". Nenhum sinal do antivírus no inventário"
		if m.Family == "windows" {
			detail += " nem no Windows"
		}
		for _, p := range s.Windows {
			if p.Active != nil && *p.Active {
				detail += "; ativo agora: " + p.Name
			}
		}
		return store.AntivirusAbsent, texto.Clip(detail, 500)
	}
	if len(signs) > 0 {
		detail += ". Instalado: " + strings.Join(signs, "; ")
	}
	return store.AntivirusStopped, texto.Clip(detail, 500)
}

// antivirusPass confere o parque e grava os alertas que abriram e fecharam.
func (a *api) antivirusPass(ctx context.Context) (opened, closed int, err error) {
	c, err := a.checkAntivirus(ctx)
	if err != nil {
		return 0, 0, err
	}
	found := make([]store.AntivirusFinding, 0, len(c.Failing))
	if len(c.Failing) > 0 {
		signs, err := a.antivirusEvidence(ctx, c.Failing)
		if err != nil {
			return 0, 0, err
		}
		for _, m := range c.Failing {
			kind, detail := m.judge(signs[m.MachineID])
			found = append(found, store.AntivirusFinding{MachineID: m.MachineID, Kind: kind, Detail: detail, At: m.At})
		}
	}
	return a.store.SaveAntivirusCheck(ctx, found, c.Fine, c.Out, a.now(), antivirusConfirm)
}

func (a *api) antivirusEvidence(ctx context.Context, failing []antivirusMiss) (map[string]antivirusSigns, error) {
	ids := make([]string, len(failing))
	out := make(map[string]antivirusSigns, len(failing))
	for i, m := range failing {
		ids[i], out[m.MachineID] = m.MachineID, antivirusSigns{}
	}
	now := a.now()
	rows, err := a.postures(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range rows {
		if s, ok := out[p.MachineID]; ok && now.Sub(p.SeenAt) <= postureStale {
			s.Windows = p.Data.Antivirus
			out[p.MachineID] = s
		}
	}
	named, err := a.store.SoftwareNamed(ctx, ids, antivirusPrograms)
	if err != nil {
		return nil, err
	}
	for id, n := range named {
		s := out[id]
		s.Program = n
		out[id] = s
	}
	db, ok := a.visionOneDB()
	if !ok {
		return out, nil
	}
	cfg, err := db.VisionOneConfig(ctx)
	if err != nil {
		return nil, err
	}
	if !v1SectionCurrent(cfg, cfg.Status.Endpoints, now) {
		return out, nil
	}
	eps, err := db.VisionOneEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range eps {
		if s, ok := out[e.MachineID]; ok && (v1OneOf(e.EPPStatus, "on", "off") || e.EPPVersion != "" || e.EPPProducts != "") {
			s.Trend = true
			out[e.MachineID] = s
		}
	}
	return out, nil
}

func (a *api) antivirusLoop(ctx context.Context) {
	if _, ok := a.shieldDB(); !ok {
		return
	}
	first, t := time.NewTimer(time.Minute), time.NewTicker(antivirusEvery)
	defer first.Stop()
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-first.C:
		case <-t.C:
		}
		rctx, cancel := context.WithTimeout(ctx, antivirusRunMax)
		opened, closed, err := a.antivirusPass(rctx)
		cancel()
		if err != nil && ctx.Err() == nil {
			a.logger.Warn("alerta do antivírus: a passada falhou; tento de novo na próxima", "error", err)
		} else if opened+closed > 0 {
			a.logger.Info("alerta do antivírus", "abertos", opened, "fechados", closed)
		}
	}
}

func antivirusKindLabel(kind string) string {
	if kind == store.AntivirusAbsent {
		return "Não instalado"
	}
	return "Instalado, mas parado"
}

// --- A tela ---------------------------------------------------------------------------------

type antivirusList struct {
	Kind, Q string
	All     bool
	Page    int
}

func parseAntivirusList(get func(string) string) antivirusList {
	l := antivirusList{All: get("estado") == "todos", Q: texto.Clip(strings.TrimSpace(get("busca")), 100), Page: 1}
	if k := get("tipo"); k == store.AntivirusAbsent || k == store.AntivirusStopped {
		l.Kind = k
	}
	if n, err := strconv.Atoi(get("pagina")); err == nil && n > 1 {
		l.Page = n
	}
	return l
}

func (l antivirusList) href(more ...string) string {
	v := url.Values{}
	if l.All {
		v.Set("estado", "todos")
	}
	if l.Kind != "" {
		v.Set("tipo", l.Kind)
	}
	if l.Q != "" {
		v.Set("busca", l.Q)
	}
	if l.Page > 1 {
		v.Set("pagina", strconv.Itoa(l.Page))
	}
	for i := 0; i+1 < len(more); i += 2 {
		v.Set(more[i], more[i+1])
	}
	if len(v) == 0 {
		return antivirusURL
	}
	return antivirusURL + "?" + v.Encode()
}

type antivirusRow struct {
	ID                               int64
	MachineID, Name, Place           string
	Kind, Level, Detail, Since, Read string
	State, StateLevel, Ack           string
	CanAck                           bool
}

type antivirusView struct {
	pageBase
	List                    antivirusList
	Top, Tabs               []alertTab
	Rows                    []antivirusRow
	Open, Unacked, Waiting  int
	Absent, Stopped         int
	Found                   int // os do filtro ainda sem reconhecimento
	MaxNote                 int
	Shown, Prev, Next, Back string
	Configured, Suspect     bool
	Unavailable             bool
	Services                []antivirusServices
	Fine, Unread, Excused   int
	NoList                  string
	PolicyHref              string
}

type antivirusServices struct{ System, Names string }

// alertTops: as duas telas de Alertas.
func alertTops(antivirus bool, perf, av int) []alertTab {
	count := func(label string, n int) string {
		if n > 0 {
			return label + " (" + thousands(n) + ")"
		}
		return label
	}
	return []alertTab{{Label: count("Desempenho", perf), Href: "/painel/alertas", Active: !antivirus}, {Label: count("Antivírus", av), Href: antivirusURL, Active: antivirus}}
}

// antivirusFiltered: os alertas do filtro.
func (a *api) antivirusFiltered(ctx context.Context, l antivirusList) ([]store.AntivirusAlert, map[string]alertPlace, error) {
	list, err := a.store.AntivirusAlerts(ctx, store.AntivirusFilter{Open: !l.All, Limit: 100_000})
	if err != nil {
		return nil, nil, err
	}
	places, err := a.alertPlaces(ctx)
	if err != nil {
		return nil, nil, err
	}
	q := foldText(l.Q)
	return slices.DeleteFunc(list, func(x store.AntivirusAlert) bool {
		p := places[x.MachineID]
		return l.Kind != "" && x.Kind != l.Kind || q != "" && !strings.Contains(foldText(p.Name+"\n"+p.Place+"\n"+x.MachineID), q)
	}), places, nil
}

// antivirusPage: GET /painel/alertas/antivirus[?tipo=ausente][&estado=todos][&busca=][&pagina=].
func (a *api) antivirusPage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	l := parseAntivirusList(q.Get)
	v := antivirusView{pageBase: a.base(r, "Computadores sem antivírus", "alertas"), MaxNote: maxAckNote, PolicyHref: antivirusPolicy}
	switch {
	case q.Has("reconhecidos"):
		v.Flash = fmt.Sprintf("%s alerta(s) reconhecido(s): saem do contador do menu e continuam abertos até o antivírus voltar.", numOnly(q.Get("reconhecidos")))
	case q.Get("erro") == "vazio":
		v.Error = "Nada mudou: marque ao menos um alerta ainda sem reconhecimento."
	case q.Get("erro") == "nota":
		v.Error = fmt.Sprintf("A nota tem no máximo %d caracteres, numa linha só.", maxAckNote)
	}
	list, places, err := a.antivirusFiltered(ctx, l)
	if err != nil {
		a.internalError(w, r, "listar os alertas do antivírus", err)
		return
	}
	perf, _, err := a.store.PerfAlertCounts(ctx)
	if err != nil {
		a.internalError(w, r, "contar alertas", err)
		return
	}
	open, err := a.store.AntivirusAlerts(ctx, store.AntivirusFilter{Open: true, Limit: 100_000})
	if err != nil {
		a.internalError(w, r, "contar alertas", err)
		return
	}
	isOpen := make(map[string]bool, len(open))
	for _, x := range open {
		isOpen[x.MachineID] = true
		switch x.Kind {
		case store.AntivirusAbsent:
			v.Absent++
		case store.AntivirusStopped:
			v.Stopped++
		}
		if x.AckAt == nil {
			v.Unacked++
		}
	}
	v.Open = len(open)
	switch c, err := a.checkAntivirus(ctx); {
	case errors.Is(err, errShieldOff):
		v.Unavailable = true
	case err != nil:
		a.internalError(w, r, "conferir os serviços do antivírus", err)
		return
	default:
		v.Configured, v.Suspect = c.configured(), c.suspect()
		v.Fine, v.Unread, v.Excused = len(c.Fine), c.Unread, c.Excused
		for _, m := range c.Failing {
			if !isOpen[m.MachineID] {
				v.Waiting++
			}
		}
		for _, s := range []struct {
			system, family string
			names          []string
		}{{"Windows", "windows", c.Policy.Windows}, {"Linux", "linux", c.Policy.Linux}, {"macOS", "darwin", c.Policy.MacOS}} {
			if len(s.names) > 0 {
				v.Services = append(v.Services, antivirusServices{s.system, strings.Join(s.names, ", ")})
			}
			if n := c.UnlistedByPlatform[s.family]; n > 0 {
				v.NoList = strings.TrimPrefix(v.NoList+", "+thousands(n)+" com "+s.system, ", ")
			}
		}
	}
	v.Top = alertTops(true, perf, v.Open)
	for _, x := range list {
		if x.ClosedAt == nil && x.AckAt == nil {
			v.Found++
		}
	}
	page, pages := pageOf(strconv.Itoa(l.Page), len(list), alertPageRows)
	from := (page - 1) * alertPageRows
	to := min(from+alertPageRows, len(list))
	l.Page = page
	v.List = l
	for _, x := range list[from:to] {
		v.Rows = append(v.Rows, a.antivirusRow(x, places[x.MachineID], v.Support))
	}
	at := func(l antivirusList, page int) string { l.Page = page; return l.href() }
	if pages > 1 {
		v.Shown = fmt.Sprintf("%d a %d de %d", from+1, to, len(list))
	}
	if page > 1 {
		v.Prev = at(l, page-1)
	}
	if page < pages {
		v.Next = at(l, page+1)
	}
	v.Back = antivirusList{Kind: l.Kind, All: l.All}.href()
	for _, t := range []struct {
		label, kind string
		all         bool
	}{{"Abertos", "", false}, {antivirusKindLabel(store.AntivirusAbsent), store.AntivirusAbsent, false}, {antivirusKindLabel(store.AntivirusStopped), store.AntivirusStopped, false}, {"Todos (90 dias)", "", true}} {
		v.Tabs = append(v.Tabs, alertTab{Label: t.label, Href: antivirusList{Kind: t.kind, All: t.all, Q: l.Q}.href(), Active: t.kind == l.Kind && t.all == l.All})
	}
	a.render(w, r, http.StatusOK, "alertas-antivirus", v)
}

func (a *api) antivirusRow(x store.AntivirusAlert, p alertPlace, support bool) antivirusRow {
	r := antivirusRow{ID: x.ID, MachineID: x.MachineID, Name: cmp.Or(p.Name, short(x.MachineID)), Place: p.Place, Kind: antivirusKindLabel(x.Kind), Level: "atencao",
		Detail: x.Detail, Since: a.stamp(x.Since), Read: a.stamp(x.SeenAt), State: "aberto", StateLevel: "erro", CanAck: support && x.ClosedAt == nil && x.AckAt == nil}
	if x.Kind == store.AntivirusAbsent {
		r.Level = "erro"
	}
	switch {
	case x.ClosedAt != nil && x.Fixed:
		r.State, r.StateLevel = "voltou a rodar em "+a.stamp(*x.ClosedAt), "ok"
	case x.ClosedAt != nil:
		r.State, r.StateLevel = "saiu da conferência em "+a.stamp(*x.ClosedAt), "ok"
	case x.AckAt != nil:
		r.State, r.StateLevel = "reconhecido", "atencao"
	}
	if x.AckAt != nil {
		r.Ack = x.AckBy + ", " + a.stamp(*x.AckAt)
		if x.AckNote != "" {
			r.Ack += ": " + x.AckNote
		}
	}
	return r
}

// ackAntivirusAction: POST /painel/alertas/antivirus/reconhecer. Os marcados, ou todos os do filtro.
func (a *api) ackAntivirusAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	l := parseAntivirusList(r.PostFormValue)
	l.All = false
	back := func(k, v string) { http.Redirect(w, r, l.href(k, v), http.StatusSeeOther) }
	note := strings.TrimSpace(r.PostFormValue("nota"))
	if utf8.RuneCountInString(note) > maxAckNote || strings.ContainsFunc(note, func(c rune) bool { return c < 0x20 || c == 0x7f }) {
		back("erro", "nota")
		return
	}
	var ids []int64
	scope := "os marcados"
	if r.PostFormValue("quais") == "todos" {
		scope = "todos os do filtro"
		list, _, err := a.antivirusFiltered(r.Context(), l)
		if err != nil {
			a.internalError(w, r, "listar os alertas do antivírus", err)
			return
		}
		for _, x := range list {
			ids = append(ids, x.ID)
		}
	} else {
		for _, v := range r.PostForm["alerta"] {
			if id, err := strconv.ParseInt(v, 10, 64); err == nil && id > 0 {
				ids = append(ids, id)
			}
		}
	}
	n, err := a.store.AckAntivirusAlerts(r.Context(), ids, s.Username, note, a.now())
	if err != nil {
		a.internalError(w, r, "reconhecer os alertas do antivírus", err)
		return
	}
	if n == 0 {
		back("erro", "vazio")
		return
	}
	a.audit(r, s, "alerta.antivirus.reconhecer", fmt.Sprintf("%d alerta(s)", n), texto.Clip(fmt.Sprintf("%s; nota: %s; ids: %v", scope, note, ids), 2000))
	back("reconhecidos", strconv.Itoa(n))
}

func init() {
	template.Must(pages.New("alertas-telas").Parse(`<nav class="abas" aria-label="alertas de quê">{{range .}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>`))
	template.Must(pages.New("alertas-antivirus").Parse(`{{template "topo" .}}
<h1>Computadores sem antivírus</h1>
{{template "alertas-telas" .Top}}
{{if .Unavailable}}<p class="aviso atencao">Esta conferência precisa do PostgreSQL.</p>
{{else if not .Configured}}<p class="aviso atencao"><strong>Nenhum serviço de antivírus cadastrado.</strong> Informe os nomes em <a href="{{.PolicyHref}}">Shield › Política</a>, em “Serviços obrigatórios do antivírus”. O Shield não precisa estar ligado.</p>
{{else if .Suspect}}<p class="aviso atencao"><strong>Quase todos aparecem sem os serviços.</strong> Confira se o nome está certo em <a href="{{.PolicyHref}}">Shield › Política</a> antes de ir até os computadores.</p>{{end}}
{{if or .Open .Configured}}
<ul class="kpis av-indicadores" aria-label="Situação do antivírus no parque">
<li><a class="kpi" href="/painel/alertas/antivirus?tipo=ausente"><span class="kpi-rot">Não instalado</span><span class="kpi-val {{cor "v-vermelho" .Absent}}">{{.Absent}}</span><span class="kpi-sub">Alertas sem indícios de instalação</span></a></li>
<li><a class="kpi" href="/painel/alertas/antivirus?tipo=parado"><span class="kpi-rot">Instalado, mas parado</span><span class="kpi-val {{cor "v-laranja" .Stopped}}">{{.Stopped}}</span><span class="kpi-sub">Alertas de serviço inativo</span></a></li>
{{if .Configured}}<li><a class="kpi" href="#servicos-av"><span class="kpi-rot">Serviços ativos</span><span class="kpi-val {{cor "v-verde" .Fine}}">{{.Fine}}</span><span class="kpi-sub">Todos os serviços monitorados</span></a></li>
<li><a class="kpi" href="#servicos-av"><span class="kpi-rot">Sem leitura há 48 h</span><span class="kpi-val">{{.Unread}}</span><span class="kpi-sub">Proteção desconhecida</span></a></li>{{end}}
</ul>{{end}}
<div class="card av-lista"><div class="card-cab"><h2>{{if .List.All}}Histórico de alertas{{else}}Alertas abertos{{end}}</h2><span class="muted">{{.Open}} abertos · {{.Unacked}} sem reconhecimento</span></div>
<nav class="abas" aria-label="filtro dos alertas">{{range .Tabs}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="page"{{end}}>{{.Label}}</a>{{end}}</nav>
<form class="busca" method="get" action="/painel/alertas/antivirus">{{if .List.All}}<input type="hidden" name="estado" value="todos">{{end}}{{with .List.Kind}}<input type="hidden" name="tipo" value="{{.}}">{{end}}<input type="search" name="busca" value="{{.List.Q}}" maxlength="100" placeholder="Computador, prédio ou sala" aria-label="buscar nos alertas"><button type="submit">Buscar</button>{{if .List.Q}} <a href="{{.Back}}">limpar</a>{{end}}</form>
{{if .Open}}<div class="rel-totais"><span>Exportar todos os alertas abertos <small class="muted">({{.Open}}) · sem os filtros da tela</small></span><span class="rel-formatos"><a href="/painel/resumo/sem-antivirus/xlsx" aria-label="Todos os alertas abertos em Excel">Excel</a><a href="/painel/resumo/sem-antivirus/csv" aria-label="Todos os alertas abertos em CSV">CSV</a></span></div>{{end}}
{{if and .Support .Found (not .List.All)}}<form id="antivirus-lote" class="lote" method="post" action="/painel/alertas/antivirus/reconhecer">{{with .List.Kind}}<input type="hidden" name="tipo" value="{{.}}">{{end}}{{with .List.Q}}<input type="hidden" name="busca" value="{{.}}">{{end}}<input type="hidden" name="pagina" value="{{.List.Page}}">
<label><input type="radio" name="quais" value="marcados" checked> os marcados na tabela</label>
<label><input type="radio" name="quais" value="todos"> todos os {{.Found}} sem reconhecimento desta lista</label>
<input name="nota" maxlength="{{.MaxNote}}" placeholder="nota (opcional): chamado, motivo" aria-label="nota">
<button type="submit">Reconhecer</button></form>{{end}}
{{if .Rows}}<div class="tabela"><table><thead><tr>{{if and .Support (not .List.All)}}<th></th>{{end}}<th>Computador</th><th>Situação</th><th>Evidência</th><th>Desde</th><th>Estado</th></tr></thead><tbody>
{{range .Rows}}<tr>{{if and $.Support (not $.List.All)}}<td>{{if .CanAck}}<input type="checkbox" name="alerta" value="{{.ID}}" form="antivirus-lote" aria-label="marcar {{.Name}}">{{end}}</td>{{end}}<td class="nowrap"><a href="/painel/maquinas/{{.MachineID}}?aba=seguranca">{{.Name}}</a>{{with .Place}}<div class="muted nota">{{.}}</div>{{end}}</td>
<td><span class="nivel-{{.Level}}">{{.Kind}}</span></td><td>{{.Detail}}</td><td class="nowrap">{{.Since}}<div class="muted nota">visto em {{.Read}}</div></td><td><span class="nivel-{{.StateLevel}}">{{.State}}</span>{{with .Ack}}<br><span class="muted">{{.}}</span>{{end}}</td></tr>
{{end}}</tbody></table></div>
{{if .Shown}}<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>{{end}}
{{else if .List.Q}}<p class="vazio"><strong>Nenhum alerta com “{{.List.Q}}”.</strong> <a href="{{.Back}}">Ver todos</a></p>
{{else if .Configured}}<p class="vazio"><strong>Nenhum alerta aqui.</strong> Consulte os serviços monitorados para conferir a cobertura.</p>{{end}}
</div>
{{if .Configured}}<div class="card" id="servicos-av"><div class="card-cab"><h2>Serviços monitorados</h2><a href="{{.PolicyHref}}">Ver política</a></div><dl class="dados">
{{range .Services}}<dt>{{.System}}</dt><dd>{{.Names}}</dd>{{end}}
<dt>Com todos rodando</dt><dd>{{.Fine}}</dd>
{{if .Waiting}}<dt>À espera da segunda leitura</dt><dd>{{.Waiting}} <span class="muted">O alerta abre se, 30 minutos depois, os serviços continuarem parados: quem acabou de ligar não entra.</span></dd>{{end}}
<dt>Sem leitura há 48 h</dt><dd>{{.Unread}} <span class="muted">Desligados, sem contato ou com o agente antigo: não dá para dizer.</span></dd>
{{with .NoList}}<dt>Sem serviço cadastrado</dt><dd>{{.}}</dd>{{end}}
{{if .Excused}}<dt>Com exceção no Shield</dt><dd>{{.Excused}}</dd>{{end}}</dl>
<p class="muted">Quando todos os serviços voltam a funcionar, o alerta é encerrado automaticamente.</p></div>{{end}}
{{template "fim" .}}`))
}
