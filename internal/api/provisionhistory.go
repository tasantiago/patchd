package api

import (
	"bytes"
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// O histórico de formatações (docs/provisionamento.md): as das fichas e também as que ninguém registrou, que o servidor percebe quando o mesmo
// equipamento volta com outra instalação. Vale para trás: os registros antigos do parque já contam essa história.

const (
	historyHref = provisionHref + "/historico"
	// historyPage: linhas por página.
	historyPage = 100
	// sameFormat: um registro reconhecido por uma ficha e pela identidade do equipamento é a mesma formatação.
	sameFormat = 48 * time.Hour
)

type formatRecord struct {
	At                                  time.Time
	Name, Tombo, Serial, Place          string
	Image, Before, After, By, Ref, Href string // By: quem autorizou; Ref: "ficha 12" ou vazio
	Machine                             string
	Outside                             bool // feita sem ficha
}

// formatHistory: todas as formatações conhecidas, da mais nova para a mais antiga.
func (a *api) formatHistory(ctx context.Context) ([]formatRecord, error) {
	orders, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 20000})
	if err != nil {
		return nil, err
	}
	links, err := a.store.IdentityLinks(ctx)
	if err != nil {
		return nil, err
	}
	all, err := a.equipByID(ctx)
	if err != nil {
		return nil, err
	}
	retired, err := a.store.RetiredMachines(ctx)
	if err != nil {
		return nil, err
	}
	for _, m := range retired {
		if _, ok := all[m.ID]; !ok {
			all[m.ID] = equip{ID: m.ID, Name: m.Hostname, OS: strings.TrimSpace(m.OSName + " " + m.OSVersion)}
		}
	}
	merges, err := a.store.MachineMergeMembers(ctx, "")
	if err != nil {
		return nil, err
	}
	root := map[string]string{}
	for _, m := range merges {
		if m.SourceID != m.TargetID {
			root[m.SourceID] = m.TargetID
		}
	}
	of := func(id string) string { return cmp.Or(root[id], id) }

	// O mesmo equipamento com outra instalação. Quem se registra pode combinar com vários registros antigos: vale o mais novo deles.
	previous := map[string]string{}
	at := map[string]time.Time{}
	var ids []string
	for _, l := range links {
		if l.Relation != identity.RelationSameHardware {
			continue
		}
		if _, ok := previous[l.MachineID]; !ok {
			ids = append(ids, l.MachineID)
		}
		previous[l.MachineID], at[l.MachineID] = l.RelatedMachineID, l.CreatedAt // em ordem de criação, que é a dos registros
	}

	var out []formatRecord
	covered := map[string][]time.Time{}
	for _, o := range orders {
		if o.InstalledAt == nil {
			continue
		}
		e := all[o.NewMachineID]
		covered[of(o.NewMachineID)] = append(covered[of(o.NewMachineID)], *o.InstalledAt)
		// A instalação refeita com o mesmo pen drive: as tentativas de antes também são desta ficha.
		for id, n := previous[o.NewMachineID], 0; id != "" && n < 10 && at[id].After(o.CreatedAt); id, n = previous[id], n+1 {
			covered[of(id)] = append(covered[of(id)], at[id])
		}
		out = append(out, formatRecord{At: *o.InstalledAt, Name: o.Hostname, Tombo: o.Tombo, Serial: o.Serial, Place: provisionPlace(o), Image: o.ImageName, Before: o.Previous, After: e.OS,
			By: o.AuthorizedBy, Ref: "ficha " + strconv.FormatInt(o.ID, 10), Href: provisionPath(o.ID), Machine: o.NewMachineID})
	}
	for _, id := range ids {
		if slices.ContainsFunc(covered[of(id)], func(t time.Time) bool { return at[id].Sub(t).Abs() < sameFormat }) {
			continue
		}
		e, was := all[id], all[previous[id]]
		now := e
		if x, ok := all[of(id)]; ok && now.Name == "" {
			now = x
		}
		serial, _ := identity.NormalizeSerial(now.Serial)
		before := was.OS
		if was.Name != "" && !strings.EqualFold(was.Name, now.Name) {
			before = strings.TrimSpace(was.Name + " · " + was.OS)
		}
		out = append(out, formatRecord{At: at[id], Name: cmp.Or(now.Name, short(id)), Tombo: now.Asset.Tombo, Serial: serial, Place: now.localText(), Before: before, After: now.OS, Href: machinePath(of(id)), Machine: id, Outside: true})
	}
	slices.SortStableFunc(out, func(x, y formatRecord) int { return y.At.Compare(x.At) })
	return out, nil
}

type historyQuery struct {
	Q, How string
	Days   int
	Page   int
}

func parseHistory(q url.Values) historyQuery {
	h := historyQuery{Q: texto.Clip(provision.Line(q.Get("q")), 120)}
	if v := q.Get("como"); v == "ficha" || v == "fora" {
		h.How = v
	}
	for _, d := range historyDays {
		if strconv.Itoa(d.Days) == q.Get("dias") {
			h.Days = d.Days
		}
	}
	h.Page, _ = strconv.Atoi(q.Get("pagina"))
	return h
}

var historyDays = []struct {
	Days  int
	Label string
}{{0, "desde sempre"}, {30, "nos últimos 30 dias"}, {90, "nos últimos 90 dias"}, {365, "no último ano"}}

func (h historyQuery) filter(l []formatRecord, now time.Time) []formatRecord {
	needle := strings.ToLower(h.Q)
	tombo := strings.TrimLeft(needle, "0")
	return slices.DeleteFunc(l, func(f formatRecord) bool {
		if h.How == "ficha" && f.Outside || h.How == "fora" && !f.Outside || h.Days > 0 && now.Sub(f.At) > time.Duration(h.Days)*24*time.Hour {
			return true
		}
		if needle == "" || tombo != "" && f.Tombo == tombo {
			return false
		}
		for _, s := range []string{f.Name, f.Serial, f.Place, f.Image, f.Before} {
			if strings.Contains(strings.ToLower(s), needle) {
				return false
			}
		}
		return true
	})
}

func (h historyQuery) values(page int) string {
	v := url.Values{}
	if h.Q != "" {
		v.Set("q", h.Q)
	}
	if h.How != "" {
		v.Set("como", h.How)
	}
	if h.Days > 0 {
		v.Set("dias", strconv.Itoa(h.Days))
	}
	if page > 1 {
		v.Set("pagina", strconv.Itoa(page))
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

type historyRow struct {
	formatRecord
	When string
}

type historyView struct {
	pageBase
	H                historyQuery
	Rows             []historyRow
	Total, Outside   int
	Days             any
	CSV, Prev, Next  string
	Shown            string
	Filtered         bool
	Again            []historyAgain // os que mais voltam
	OutsideAvailable bool
}

type historyAgain struct {
	Name, Href string
	N          int
}

// provisionHistoryPage: GET /painel/provisionamento/historico.
func (a *api) provisionHistoryPage(w http.ResponseWriter, r *http.Request) {
	v := historyView{pageBase: a.base(r, "Histórico de formatações", "provisionamento"), H: parseHistory(r.URL.Query()), Days: historyDays}
	all, err := a.formatHistory(r.Context())
	if err != nil {
		a.internalError(w, r, "montar o histórico de formatações", err)
		return
	}
	v.Again = formattedAgain(all)
	l := v.H.filter(all, a.now())
	v.Total, v.Filtered = len(l), v.H.values(0) != ""
	for _, f := range l {
		if f.Outside {
			v.Outside++
		}
	}
	page, pages := pageOf(strconv.Itoa(max(v.H.Page, 1)), len(l), historyPage)
	from, to := (page-1)*historyPage, min(page*historyPage, len(l))
	for _, f := range l[from:to] {
		v.Rows = append(v.Rows, historyRow{f, a.stamp(f.At)})
	}
	v.CSV = historyHref + ".csv" + v.H.values(0)
	if page > 1 {
		v.Prev = historyHref + v.H.values(page-1)
	}
	if page < pages {
		v.Next = historyHref + v.H.values(page+1)
	}
	if pages > 1 {
		v.Shown = strconv.Itoa(from+1) + "–" + strconv.Itoa(to) + " de " + strconv.Itoa(len(l))
	}
	a.render(w, r, http.StatusOK, "provisionamento-historico", v)
}

// formattedAgain: os equipamentos formatados três vezes ou mais: formatar não está resolvendo.
func formattedAgain(l []formatRecord) []historyAgain {
	n, last := map[string]int{}, map[string]formatRecord{}
	var order []string
	for _, f := range l {
		k := cmp.Or(f.Serial, f.Tombo)
		if k == "" {
			continue
		}
		if n[k]++; n[k] == 1 {
			last[k], order = f, append(order, k)
		}
	}
	var out []historyAgain
	for _, k := range order {
		if n[k] >= 3 {
			out = append(out, historyAgain{last[k].Name, historyHref + "?" + url.Values{"q": {k}}.Encode(), n[k]})
		}
	}
	slices.SortStableFunc(out, func(x, y historyAgain) int { return y.N - x.N })
	return out[:min(len(out), 10)]
}

// provisionHistoryCSV: GET /painel/provisionamento/historico.csv, com o mesmo filtro.
func (a *api) provisionHistoryCSV(w http.ResponseWriter, r *http.Request) {
	all, err := a.formatHistory(r.Context())
	if err != nil {
		a.internalError(w, r, "montar o histórico de formatações", err)
		return
	}
	header := []string{"quando_utc", "computador", "tombo", "serie", "destino", "imagem", "antes", "depois", "autorizado_por", "registro"}
	l := parseHistory(r.URL.Query()).filter(all, a.now())
	data := make([][]string, 0, len(l))
	for _, f := range l {
		data = append(data, []string{export.When(f.At), f.Name, f.Tombo, f.Serial, f.Place, f.Image, f.Before, f.After, f.By, cmp.Or(f.Ref, "sem ficha")})
	}
	a.sendCSV(w, r, "patchd-formatacoes-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

func init() {
	template.Must(pages.New("provisionamento-historico").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "historico")}}
<header class="pv-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Consulte as formatações com ficha e as reinstalações identificadas pelo patchd sem ficha. <a href="/painel/provisionamento/resultados">Que imagem deu certo em que modelo</a></p></div></header>
<div class="card pv-historico"><form class="busca" method="get" action="/painel/provisionamento/historico"><label class="sr" for="ph-q">Procurar</label><input type="search" id="ph-q" name="q" value="{{.H.Q}}" maxlength="120" placeholder="Tombo, série, nome, setor ou imagem">
<label class="sr" for="ph-como">Quais</label><select id="ph-como" name="como"><option value="">Todas</option><option value="ficha"{{if eq .H.How "ficha"}} selected{{end}}>Com ficha</option><option value="fora"{{if eq .H.How "fora"}} selected{{end}}>Sem ficha</option></select>
<label class="sr" for="ph-dias">Quando</label><select id="ph-dias" name="dias">{{$d := .H.Days}}{{range .Days}}<option value="{{.Days}}"{{if eq .Days $d}} selected{{end}}>{{.Label}}</option>{{end}}</select><button type="submit">Procurar</button></form></div>
{{if .Again}}<p class="aviso atencao"><b>Formatados três vezes ou mais:</b> {{range $i, $x := .Again}}{{if $i}}, {{end}}<a href="{{$x.Href}}">{{$x.Name}}</a> ({{$x.N}}){{end}}. Formatar pode não estar resolvendo o problema deles.</p>{{end}}
<div class="card"><div class="card-cab"><h2>{{.Total}} {{if eq .Total 1}}formatação{{else}}formatações{{end}}</h2><span class="muted">{{if .Outside}}{{.Outside}} sem ficha{{end}}</span>{{if .Rows}}<a class="btn sec" href="{{.CSV}}">Baixar planilha</a>{{end}}</div>
{{if .Rows}}<ul class="pv-lista hi-lista">{{range .Rows}}<li class="pv-item"><div class="hi-quando"><span>{{.When}}</span>{{if .By}}<small class="muted">autorizada por {{.By}}</small>{{end}}</div><div class="pv-quem"><a href="{{.Href}}">{{.Name}}</a><small class="muted">{{if .Tombo}}tombo {{.Tombo}}{{if .Serial}} · {{end}}{{end}}{{if .Serial}}série {{.Serial}}{{end}}</small></div><div class="hi-que">{{if .Outside}}<span class="nivel-pill">sem ficha</span>{{else}}<span>{{.Image}}</span>{{end}}{{if .Before}}<small class="muted">antes {{.Before}}</small>{{end}}{{if .After}}<small class="muted">agora {{.After}}</small>{{end}}</div><div class="pv-para">{{if .Place}}<span>{{.Place}}</span>{{else}}<span class="muted">sem destino na ficha</span>{{end}}</div></li>{{end}}</ul>
{{if .Shown}}<p class="muted">{{.Shown}}{{if .Prev}} · <a href="{{.Prev}}">Anteriores</a>{{end}}{{if .Next}} · <a href="{{.Next}}">Próximas</a>{{end}}</p>{{end}}
{{else}}<p class="vazio"><strong>{{if .Filtered}}Nenhuma formatação com esse filtro{{else}}Nenhuma formatação conhecida{{end}}</strong>{{if not .Filtered}}Elas aparecem quando um equipamento do parque volta com o sistema reinstalado.{{end}}</p>{{end}}</div>
</div>{{template "fim"}}`))
}
