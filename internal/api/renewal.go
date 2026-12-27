package api

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/protocol"
	renew "github.com/tasantiago/patchd/internal/renewal"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Qual trocar primeiro (docs/renovacao.md): os computadores em ordem de necessidade, com o motivo, para o pedido de compra.

const (
	renewalURL       = "/painel/renovacao"
	renewalHealthAge = 180 * 24 * time.Hour // o tipo do disco e a bateria mudam devagar
	maxRenewal       = 300                  // na tela; o resto, na planilha
)

type renewalRow struct {
	ID, Name, Tombo, Model, Building, Room, CPU string
	Memory                                      uint64
	Place                                       string // a chave do prédio
	LastSeen                                    time.Time
	renew.Result
	N int // a ordem, na lista escolhida
}

// sysDisk: "HDD", "SSD" ou vazio, do disco do sistema. O diagnóstico sabe; sem ele, o modelo que o Windows informa.
func sysDisk(state *protocol.Disk, seen []protocol.DiagDisk) (kind string, failing bool) {
	var d protocol.DiagDisk
	if len(seen) == 1 {
		d = seen[0]
	}
	for _, x := range seen {
		if state != nil && state.Model != "" && strings.EqualFold(strings.TrimSpace(x.Model), strings.TrimSpace(state.Model)) {
			d = x
		}
		failing = failing || x.Failing != nil && *x.Failing
	}
	if d.Kind == "NVMe" {
		d.Kind = "SSD"
	}
	kind = d.Kind
	if kind == "" && state != nil {
		kind = renew.DiskKind(state.Model, state.Bus)
	}
	return cmp.Or(kind, renew.DiskKind(d.Model, "")), failing
}

// ownFalls: quantas quedas do próprio computador (as mesmas de diagnose.Falls).
func ownFalls(e protocol.Experience) (n int) {
	for _, c := range e.Crashes {
		switch c.Kind {
		case protocol.DiagCrashSystem, protocol.DiagCrashHeat, protocol.DiagCrashDisk, protocol.DiagCrashFiles:
			n += c.Count
		case protocol.DiagCrashPower:
			if c.Count >= 3 {
				n += c.Count
			}
		}
	}
	return n
}

// renewalRows: o parque inteiro, menos servidores, máquinas virtuais e os desaparecidos (ninguém reaproveita um roubado), de quem tem mais motivos para quem tem menos.
func (a *api) renewalRows(ctx context.Context) ([]renewalRow, error) {
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return nil, err
	}
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return nil, err
	}
	readings, err := a.store.HealthReadings(ctx, a.now().Add(-renewalHealthAge))
	if err != nil {
		return nil, err
	}
	health := make(map[string]store.MachineHealth, len(readings))
	for _, h := range readings {
		health[h.MachineID] = h
	}
	list, err := a.store.Experiences(ctx, a.now().Add(-slowFresh))
	if err != nil {
		return nil, err
	}
	exp := make(map[string]protocol.Experience, len(list))
	for _, x := range list {
		exp[x.MachineID] = x.Data
	}
	cases, err := a.store.MissingCases(ctx, store.MissingFilter{Open: true, Limit: 5000})
	if err != nil {
		return nil, err
	}
	gone := make(map[string]bool, len(cases))
	for _, c := range cases {
		gone[c.MachineID] = true
	}
	out := make([]renewalRow, 0, len(fleet))
	for _, e := range fleet {
		if gone[e.ID] || e.Category == "Virtual" || e.Category == "Servidor" || strings.Contains(e.OS, "Server") {
			continue
		}
		h, x := health[e.ID], exp[e.ID]
		f := renew.Facts{Windows: strings.Contains(e.OS, "Windows"), OSName: e.OS, CPU: hw[e.ID].CPU, Memory: hw[e.ID].Memory, TPM: e.FWTPM, Falls: ownFalls(x), LastSeen: e.LastSeen}
		f.Disk, f.DiskFailing = sysDisk(e.SysDisk, h.Disks)
		if h.Battery != nil {
			f.Battery = h.Battery.Health
		}
		if x.Boot != nil {
			f.BootSeconds = x.Boot.Typical
		}
		place := cmp.Or(e.Loc.Building, visitNoPlace)
		out = append(out, renewalRow{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), Tombo: e.Asset.Tombo, Model: strings.TrimSpace(e.Manufacturer + " " + e.Model), Building: placeOrNone(place), Place: place, Room: texto.PlaceName(e.Loc.Room),
			CPU: f.CPU, Memory: f.Memory, LastSeen: e.LastSeen, Result: renew.Judge(f, a.now())})
	}
	slices.SortStableFunc(out, func(x, y renewalRow) int {
		return cmp.Or(cmp.Compare(y.Weight, x.Weight), compareText(x.Name, y.Name))
	})
	return out, nil
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type renewalQuery struct {
	Place string
	See   renew.Verdict
}

func parseRenewalQuery(v url.Values) renewalQuery {
	q := renewalQuery{Place: texto.Clip(v.Get("predio"), 200), See: renew.Replace}
	if s := renew.Verdict(v.Get("ver")); slices.Contains(renew.Verdicts, s) {
		q.See = s
	}
	return q
}

func (q renewalQuery) href(path string, see renew.Verdict) string {
	v := url.Values{"ver": {string(see)}}
	if q.Place != "" {
		v.Set("predio", q.Place)
	}
	return path + "?" + v.Encode()
}

type renewalKPI struct {
	Label, Sub, Href, Class string
	N                       int
	Active                  bool
}

type renewalPlace struct {
	Key, Name string
	N         int // a trocar
	Selected  bool
}

type renewalView struct {
	pageBase
	Query  renewalQuery
	KPIs   []renewalKPI
	Places []renewalPlace
	Rows   []renewalRow
	More   int
	Buy    []string
	CSV    string
	Where  string // o prédio escolhido
	Total  int
}

var renewalSubs = map[renew.Verdict][2]string{
	renew.Replace: {"nivel-erro", "não compensa consertar"}, renew.Upgrade: {"nivel-atencao", "SSD, memória ou bateria"}, renew.Idle: {"", fmt.Sprintf("sem contato há %d dias ou mais", renew.IdleDays)},
	renew.Keep: {"nivel-ok", "sem nada a comprar"}, renew.Unknown: {"", "o inventário não chegou"},
}

// count: "1 computador", "3 computadores".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return strconv.Itoa(n) + " " + many
}

// renewalPage: GET /painel/renovacao (predio, ver).
func (a *api) renewalPage(w http.ResponseWriter, r *http.Request) {
	all, err := a.renewalRows(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "montar o plano de renovação", err)
		return
	}
	q := parseRenewalQuery(r.URL.Query())
	v := renewalView{pageBase: a.base(r, "Renovação", "renovacao"), Query: q, CSV: q.href(renewalURL+".csv", q.See)}
	n, parts, places := map[renew.Verdict]int{}, map[renew.Part]int{}, map[string]*renewalPlace{}
	for _, x := range all {
		p := places[x.Place]
		if p == nil {
			p = &renewalPlace{Key: x.Place, Name: x.Building, Selected: x.Place == q.Place}
			places[x.Place] = p
		}
		p.N += boolInt(x.Verdict == renew.Replace)
		if q.Place != "" && x.Place != q.Place {
			continue
		}
		v.Total++
		n[x.Verdict]++
		for _, y := range x.Parts {
			parts[y]++
		}
		if x.Verdict != q.See {
			continue
		}
		x.N = n[x.Verdict]
		if len(v.Rows) == maxRenewal {
			v.More++
			continue
		}
		v.Rows = append(v.Rows, x)
	}
	if q.Place != "" {
		p := places[q.Place]
		if p == nil {
			http.NotFound(w, r)
			return
		}
		v.Where = p.Name
	}
	for _, p := range places {
		v.Places = append(v.Places, *p)
	}
	slices.SortFunc(v.Places, func(x, y renewalPlace) int {
		return cmp.Or(cmp.Compare(boolInt(x.Key == visitNoPlace), boolInt(y.Key == visitNoPlace)), compareText(x.Name, y.Name))
	})
	for _, k := range renew.Verdicts {
		if k == renew.Unknown && n[k] == 0 {
			continue
		}
		v.KPIs = append(v.KPIs, renewalKPI{Label: k.Label(), Sub: renewalSubs[k][1], Class: renewalSubs[k][0], N: n[k], Href: q.href(renewalURL, k), Active: k == q.See})
	}
	for _, x := range []struct {
		n         int
		one, many string
	}{{n[renew.Replace], "computador", "computadores"}, {parts[renew.PartSSD], "SSD", "SSDs"}, {parts[renew.PartMemory], "pente de memória", "pentes de memória"}, {parts[renew.PartBattery], "bateria de notebook", "baterias de notebook"}} {
		if x.n > 0 {
			v.Buy = append(v.Buy, count(x.n, x.one, x.many))
		}
	}
	a.render(w, r, http.StatusOK, "renovacao", v)
}

// renewalCSV: GET /painel/renovacao.csv, com o mesmo filtro da tela.
func (a *api) renewalCSV(w http.ResponseWriter, r *http.Request) {
	all, err := a.renewalRows(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "montar o plano de renovação", err)
		return
	}
	q, data := parseRenewalQuery(r.URL.Query()), [][]string{}
	for _, x := range all {
		if x.Verdict != q.See || q.Place != "" && x.Place != q.Place {
			continue
		}
		year, memory := "", ""
		if x.Year > 0 {
			year = strconv.Itoa(x.Year)
		}
		if x.Memory > 0 {
			memory = strconv.FormatUint((x.Memory+1<<30-1)>>30, 10)
		}
		parts := make([]string, len(x.Parts))
		for i, p := range x.Parts {
			parts[i] = string(p)
		}
		data = append(data, []string{strconv.Itoa(len(data) + 1), x.ID, x.Name, x.Tombo, x.Building, x.Room, x.Model, x.CPU, year, memory, x.Verdict.Label(), strings.Join(parts, ", "), strings.Join(x.Reasons, "; "), export.When(x.LastSeen)})
	}
	header := []string{"ordem", "id", "computador", "tombo", "predio", "sala", "modelo", "processador", "ano_do_processador", "memoria_gb", "recomendacao", "pecas", "motivos", "visto_em_utc"}
	a.sendCSV(w, r, "patchd-renovacao-"+string(q.See)+"-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

func init() {
	template.Must(pages.New("renovacao").Parse(`{{template "topo" .}}<div class="visita folha-f">
<h1>Qual trocar primeiro{{with .Where}}: {{.}}{{end}}</h1>
<p class="muted">Quem tem mais motivos vem antes. Servidores, máquinas virtuais e desaparecidos ficam de fora.<span class="so-tela"> Para o papel: Ctrl+P (⌘P no Mac).</span></p>
{{if not .Total}}<p class="vazio"><strong>Nenhum computador para avaliar</strong>A lista aparece quando o primeiro inventário chegar.</p>{{else}}
<ul class="kpis so-tela">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
{{if .Buy}}<p class="aviso"><b>Para comprar:</b> {{range $i, $b := .Buy}}{{if $i}}; {{end}}{{$b}}{{end}}.</p>{{end}}
<div class="card"><div class="card-cab"><h2>{{.Query.See.Label}}</h2><a class="so-tela" href="{{.CSV}}">Baixar planilha</a></div><form class="busca so-tela" method="get" action="/painel/renovacao"><input type="hidden" name="ver" value="{{.Query.See}}"><label for="rn-predio" class="sr">Prédio</label><select id="rn-predio" name="predio"><option value="">Todos os prédios</option>{{range .Places}}<option value="{{.Key}}"{{if .Selected}} selected{{end}}>{{.Name}}{{if .N}} ({{.N}} a trocar){{end}}</option>{{end}}</select><button type="submit">Ver</button></form>
{{if .Rows}}<div class="tabela lista-v"><table><thead><tr><th>Nº</th><th>Computador</th><th>Onde</th><th>Processador</th><th>Por quê</th></tr></thead><tbody>
{{range .Rows}}<tr><td class="num feito">{{.N}}</td><td><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a>{{if .Tombo}}<br><small class="muted">tombo {{.Tombo}}</small>{{end}}{{if .Model}}<br><small class="muted">{{.Model}}</small>{{end}}{{if $.Support}}<br><small class="so-tela"><a href="/painel/provisionamento/nova?substitui={{.ID}}">Preparar a troca</a></small>{{end}}</td><td>{{.Building}}{{if .Room}}<br><small class="muted">{{.Room}}</small>{{end}}</td><td>{{if .CPU}}{{.CPU}}{{else}}<span class="muted">não informado</span>{{end}}</td>
<td>{{if .Parts}}<b>Comprar: {{range $j, $p := .Parts}}{{if $j}}, {{end}}{{$p}}{{end}}</b>{{end}}{{if .Reasons}}<ul class="motivos-v">{{range .Reasons}}<li>{{.}}</li>{{end}}</ul>{{else}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}: baixe a planilha para ver todos.</p>{{end}}
{{else}}<p class="vazio">Nenhum computador nesta situação.</p>{{end}}</div>{{end}}</div>
{{template "fim" .}}`))
}
