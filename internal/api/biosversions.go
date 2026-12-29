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

	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// A versão da BIOS de cada modelo (docs/bios-versoes.md): quem está atrasado em relação aos iguais, e quem está abaixo da mínima que a casa escolheu. O patchd
// compara o parque com ele mesmo: não pergunta nada ao fabricante, e não baixa nem grava firmware.

const (
	biosVerURL    = "/painel/bios/versoes"
	maxBIOSVerRow = 300 // na tela; o resto, na planilha
)

// As situações de um computador, na ordem da tela.
const (
	biosBelow   = "abaixo"
	biosBehind  = "atrasado"
	biosNewest  = "em-dia"
	biosUnknown = "sem-comparar"
)

type biosVerState struct{ Key, Label, One, Sub, Class string }

var biosVerStates = []biosVerState{
	{biosBelow, "Abaixo da mínima", "abaixo da mínima", "a casa exige uma mais nova", "nivel-erro"},
	{biosBehind, "Atrasados", "há mais nova num igual", "há mais nova num igual", "nivel-atencao"},
	{biosNewest, "Em dia", "em dia", "a mais nova do modelo no parque", "nivel-ok"},
	{biosUnknown, "Sem comparar", "não dá para comparar", "falta a versão, a data ou o modelo", ""},
}

// biosModel é um modelo e o que se vê dele no parque.
type biosModel struct {
	Key, Name string
	N         int
	Versions  []biosVersionN // da mais nova para a mais antiga
	Min       *store.BIOSMinimum
	State     map[string]int
	newest    biosver.Version
	Href      string
	Below     int
	Behind    int
}

type biosVersionN struct {
	biosver.Version
	N         int
	DateLabel string
	Newest    bool
	Below     bool
	IsMin     bool
}

func dateLabel(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("02/01/2006")
}

func (v biosVersionN) Label() string { return cmp.Or(v.Text, "sem versão") }

// biosModels junta o parque por modelo. Máquina virtual e Mac ficam de fora: a BIOS da primeira é do hipervisor, e a do segundo vem com o macOS.
func biosModels(hw map[string]store.MachineHardware, mins []store.BIOSMinimum) (models map[string]*biosModel, of map[string]string) {
	models, of = map[string]*biosModel{}, map[string]string{}
	type vkey struct {
		model, text string
	}
	count := map[vkey]*biosVersionN{}
	ids := make([]string, 0, len(hw))
	for id := range hw {
		ids = append(ids, id)
	}
	slices.Sort(ids) // a mesma tela para os mesmos dados
	for _, id := range ids {
		h := hw[id]
		key, name, ok := biosver.Model(h.Manufacturer, h.Model)
		if !ok || biosSkip(h) {
			continue
		}
		of[id] = key
		m := models[key]
		if m == nil {
			m = &biosModel{Key: key, Name: name, State: map[string]int{}, Href: biosVerURL + "?" + url.Values{"modelo": {key}}.Encode()}
			models[key] = m
		}
		m.N++
		v := biosver.New(h.BIOSVersion, h.BIOSDate)
		if v.Text == "" && v.Date.IsZero() {
			continue
		}
		k := vkey{key, strings.ToLower(v.Text)}
		if count[k] == nil {
			count[k] = &biosVersionN{Version: v}
		}
		c := count[k]
		c.N++
		if c.Date.IsZero() {
			c.Date = v.Date
		}
	}
	for k, c := range count {
		c.DateLabel = dateLabel(c.Date)
		models[k.model].Versions = append(models[k.model].Versions, *c)
	}
	for _, x := range mins {
		if m := models[x.Model]; m != nil {
			m.Min = &x
		}
	}
	for _, m := range models {
		slices.SortFunc(m.Versions, func(a, b biosVersionN) int {
			if n, ok := biosver.Compare(b.Version, a.Version); ok && n != 0 {
				return n
			}
			return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.Text, b.Text))
		})
		// A mais nova é a que nenhuma outra supera; sem ordem entre as que sobram, não há "a mais nova".
		for _, v := range m.Versions {
			if !slices.ContainsFunc(m.Versions, func(o biosVersionN) bool { n, ok := biosver.Compare(v.Version, o.Version); return !ok || n < 0 }) {
				m.newest = v.Version
				break
			}
		}
		for i := range m.Versions {
			v := &m.Versions[i]
			v.Newest = m.newest.Text != "" && len(m.Versions) > 1 && strings.EqualFold(v.Text, m.newest.Text)
			if m.Min != nil {
				n, ok := biosver.Compare(v.Version, biosver.Version{Text: m.Min.Version, Date: m.Min.Released})
				v.Below, v.IsMin = ok && n < 0, ok && n == 0
			}
		}
	}
	return models, of
}

func biosSkip(h store.MachineHardware) bool {
	s := strings.ToLower(h.Manufacturer + " " + h.Model)
	for _, x := range []string{"apple", "vmware", "virtualbox", "innotek", "qemu", "kvm", "virtual machine", "xen", "red hat", "nutanix", "openstack", "google compute", "amazon ec2"} {
		if strings.Contains(s, x) {
			return true
		}
	}
	return false
}

// judge diz a situação de um computador do modelo.
func (m *biosModel) judge(v biosver.Version) string {
	if v.Text == "" && v.Date.IsZero() {
		return biosUnknown
	}
	if m.Min != nil {
		switch n, ok := biosver.Compare(v, biosver.Version{Text: m.Min.Version, Date: m.Min.Released}); {
		case !ok:
			return biosUnknown
		case n < 0:
			return biosBelow
		}
	}
	if m.newest.Text == "" {
		return biosUnknown
	}
	switch n, ok := biosver.Compare(v, m.newest); {
	case !ok:
		return biosUnknown
	case n < 0:
		return biosBehind
	}
	return biosNewest
}

func biosVerStateOf(key string) biosVerState {
	for _, s := range biosVerStates {
		if s.Key == key {
			return s
		}
	}
	return biosVerState{}
}

type biosVerRow struct {
	ID, Name, Tombo, Model, Building, Room, Version, Date, State, Label, Class, Seen string
	lastSeen                                                                         time.Time
	version                                                                          biosver.Version
}

type biosVerView struct {
	pageBase
	KPIs     []renewalKPI
	Models   []*biosModel
	One      *biosModel // a página de um modelo
	See      string
	SeeLabel string
	Rows     []biosVerRow
	More     int
	Total    int
	CSV      string
}

// biosVersions monta tudo: os modelos e a situação de cada computador.
func (a *api) biosVersions(ctx context.Context) (map[string]*biosModel, []biosVerRow, error) {
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return nil, nil, err
	}
	mins, err := a.store.BIOSMinimums(ctx)
	if err != nil {
		return nil, nil, err
	}
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return nil, nil, err
	}
	known := make(map[string]bool, len(fleet))
	for _, e := range fleet {
		known[e.ID] = true
	}
	for id := range hw { // o registro que foi mesclado a outro não conta duas vezes
		if !known[id] {
			delete(hw, id)
		}
	}
	models, of := biosModels(hw, mins)
	rows := make([]biosVerRow, 0, len(fleet))
	for _, e := range fleet {
		m := models[of[e.ID]]
		if m == nil {
			continue
		}
		v := biosver.New(hw[e.ID].BIOSVersion, hw[e.ID].BIOSDate)
		s := m.judge(v)
		m.State[s]++
		look := biosVerStateOf(s)
		rows = append(rows, biosVerRow{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), Tombo: e.Asset.Tombo, Model: m.Name, Building: placeOrNone(cmp.Or(e.Loc.Building, visitNoPlace)), Room: texto.PlaceName(e.Loc.Room),
			Version: v.Text, Date: dateLabel(v.Date), State: s, Label: look.One, Class: look.Class, Seen: a.stamp(e.LastSeen), lastSeen: e.LastSeen, version: v})
	}
	for _, m := range models {
		m.Below, m.Behind = m.State[biosBelow], m.State[biosBehind]
	}
	rank := func(s string) int {
		return slices.IndexFunc(biosVerStates, func(x biosVerState) bool { return x.Key == s })
	}
	slices.SortStableFunc(rows, func(x, y biosVerRow) int {
		if n := cmp.Or(cmp.Compare(rank(x.State), rank(y.State)), compareText(x.Model, y.Model)); n != 0 {
			return n
		}
		if n, ok := biosver.Compare(x.version, y.version); ok && n != 0 {
			return n
		}
		return compareText(x.Name, y.Name)
	})
	return models, rows, nil
}

// biosVersionPage: GET /painel/bios/versoes (modelo, ver).
func (a *api) biosVersionPage(w http.ResponseWriter, r *http.Request) {
	models, rows, err := a.biosVersions(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler as versões da BIOS", err)
		return
	}
	q := r.URL.Query()
	v := biosVerView{pageBase: a.base(r, "Versões da BIOS", "bios-versoes"), See: q.Get("ver")}
	if v.SeeLabel = biosVerStateOf(v.See).Label; v.SeeLabel == "" {
		v.See = ""
	}
	model := q.Get("modelo")
	if model != "" {
		if v.One = models[model]; v.One == nil {
			http.NotFound(w, r)
			return
		}
	}
	switch {
	case q.Get("minima") == "definida":
		v.Flash = "Mínima gravada. Quem está abaixo dela aparece na lista."
	case q.Get("minima") == "retirada":
		v.Flash = "Este modelo não tem mais uma mínima."
	case q.Get("erro") == "versao":
		v.Error = "Escolha uma das versões que os computadores deste modelo informam. Nada mudou."
	}
	state := map[string]int{}
	for _, x := range rows {
		if model != "" && x.Model != v.One.Name {
			continue
		}
		v.Total++
		state[x.State]++
		if (model == "" && v.See == "") || (v.See != "" && x.State != v.See) {
			continue
		}
		if len(v.Rows) == maxBIOSVerRow {
			v.More++
			continue
		}
		v.Rows = append(v.Rows, x)
	}
	href := func(path, see string) string {
		p := url.Values{}
		if model != "" {
			p.Set("modelo", model)
		}
		if see != "" {
			p.Set("ver", see)
		}
		if len(p) == 0 {
			return path
		}
		return path + "?" + p.Encode()
	}
	for _, s := range biosVerStates {
		k := renewalKPI{Label: s.Label, Sub: s.Sub, Class: s.Class, N: state[s.Key], Href: href(biosVerURL, s.Key), Active: s.Key == v.See}
		if k.Active { // clicar de novo volta
			k.Href = href(biosVerURL, "")
		}
		v.KPIs = append(v.KPIs, k)
	}
	v.CSV = href(biosVerURL+".csv", v.See)
	if model == "" && v.See == "" {
		for _, m := range models {
			v.Models = append(v.Models, m)
		}
		slices.SortFunc(v.Models, func(x, y *biosModel) int {
			return cmp.Or(cmp.Compare(y.Below, x.Below), cmp.Compare(y.Behind, x.Behind), cmp.Compare(y.N, x.N), compareText(x.Name, y.Name))
		})
	}
	a.render(w, r, http.StatusOK, "bios-versoes", v)
}

// biosVersionCSV: GET /painel/bios/versoes.csv, com o mesmo filtro.
func (a *api) biosVersionCSV(w http.ResponseWriter, r *http.Request) {
	models, rows, err := a.biosVersions(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler as versões da BIOS", err)
		return
	}
	q, data := r.URL.Query(), [][]string{}
	name := ""
	if k := q.Get("modelo"); k != "" {
		if models[k] == nil {
			http.NotFound(w, r)
			return
		}
		name = models[k].Name
	}
	for _, x := range rows {
		if (name != "" && x.Model != name) || (q.Get("ver") != "" && x.State != q.Get("ver")) {
			continue
		}
		data = append(data, []string{x.ID, x.Name, x.Tombo, x.Building, x.Room, x.Model, x.Version, x.Date, x.Label, export.When(x.lastSeen)})
	}
	header := []string{"id", "computador", "tombo", "predio", "sala", "modelo", "versao_da_bios", "publicada_em", "situacao", "visto_em_utc"}
	a.sendCSV(w, r, "patchd-bios-versoes-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

// biosMinimumAction: POST /painel/bios/versoes/minima (modelo, versao). A versão é escolhida entre as que o parque mostra: uma digitada errado cobraria todo mundo.
func (a *api) biosMinimumAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	models, _, err := a.biosVersions(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as versões da BIOS", err)
		return
	}
	m := models[r.PostFormValue("modelo")]
	if m == nil {
		http.NotFound(w, r)
		return
	}
	text := r.PostFormValue("versao")
	if text == "" {
		removed, err := a.store.DeleteBIOSMinimum(r.Context(), m.Key)
		if err != nil {
			a.internalError(w, r, "tirar a mínima", err)
			return
		}
		if removed {
			a.audit(r, s, "bios.minima.retirar", m.Name, "sem versão mínima")
		}
		http.Redirect(w, r, m.Href+"&minima=retirada", http.StatusSeeOther)
		return
	}
	i := slices.IndexFunc(m.Versions, func(v biosVersionN) bool { return v.Text != "" && v.Text == text })
	if i < 0 {
		http.Redirect(w, r, m.Href+"&erro=versao", http.StatusSeeOther)
		return
	}
	v := m.Versions[i]
	if err := a.store.SetBIOSMinimum(r.Context(), store.BIOSMinimum{Model: m.Key, Name: m.Name, Version: v.Text, Released: v.Date, SetBy: s.Username, SetAt: a.now()}); err != nil {
		a.internalError(w, r, "gravar a mínima", err)
		return
	}
	a.audit(r, s, "bios.minima.definir", m.Name, "mínima "+v.Text)
	http.Redirect(w, r, m.Href+"&minima=definida", http.StatusSeeOther)
}

// biosVersionSummary: a linha da versão no resumo da aba BIOS de uma máquina.
func (a *api) biosVersionSummary(ctx context.Context, id string) (row biosSummaryRow, ok bool, err error) {
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return row, false, err
	}
	mins, err := a.store.BIOSMinimums(ctx)
	if err != nil {
		return row, false, err
	}
	models, of := biosModels(hw, mins)
	m := models[of[id]]
	if m == nil {
		return row, false, nil
	}
	v := biosver.New(hw[id].BIOSVersion, hw[id].BIOSDate)
	row = biosSummaryRow{Item: "Versão da BIOS", Help: "Comparada com a dos computadores do mesmo modelo.", State: cmp.Or(v.Text, "O inventário não diz"), Href: m.Href}
	if d := dateLabel(v.Date); d != "" {
		row.Detail = "publicada em " + d
	}
	switch m.judge(v) {
	case biosBelow:
		row.Level, row.Standard, row.StdLevel = "erro", "abaixo da mínima, "+m.Min.Version, "erro"
	case biosBehind:
		row.Level = "atencao"
		n := 0
		for _, x := range m.Versions {
			if c, ok := biosver.Compare(v, x.Version); ok && c < 0 {
				n += x.N
			}
		}
		row.Detail = strings.TrimPrefix(row.Detail+fmt.Sprintf(" · %s com uma mais nova", count(n, "igual", "iguais")), " · ")
		if m.Min != nil {
			row.Standard, row.StdLevel = "conforme a mínima", "ok"
		}
	case biosNewest:
		row.Level = "ok"
		if m.Min != nil {
			row.Standard, row.StdLevel = "conforme a mínima", "ok"
		}
		if m.N > 1 {
			row.Detail = strings.TrimPrefix(row.Detail+" · a mais nova entre "+strconv.Itoa(m.N)+" iguais", " · ")
		}
	}
	return row, true, nil
}

func init() {
	template.Must(pages.New("bios-versoes").Parse(`{{template "topo" .}}
{{if .One}}<p><a href="/painel/bios/versoes">← Todos os modelos</a></p>{{end}}
<h1>Versões da BIOS{{with .One}}: {{.Name}}{{end}}</h1>
<p class="muted">Cada computador comparado com os iguais a ele. O patchd não consulta o fabricante, e não baixa nem grava firmware. </p>
<p><a href="/painel/bios/certificados">Certificados do Secure Boot →</a> · <a href="/painel/bios/mudancas">Ver o que mudou na BIOS →</a></p>
{{if not .Total}}<p class="vazio"><strong>Nada para comparar ainda</strong>A lista aparece quando os inventários chegarem. Máquinas virtuais e Macs ficam de fora.</p>{{else}}
<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
{{with .One}}<div class="card"><div class="card-cab"><h2>As versões deste modelo</h2><span class="muted">{{.N}} {{if eq .N 1}}computador{{else}}computadores{{end}}</span></div>
{{if .Versions}}<div class="tabela"><table><thead><tr><th>Versão</th><th>Publicada em</th><th>Computadores</th><th>Situação</th></tr></thead><tbody>
{{range .Versions}}<tr><td><b>{{.Label}}</b></td><td>{{or .DateLabel "—"}}</td><td class="num">{{.N}}</td><td>{{if .Below}}<span class="nivel-erro">abaixo da mínima</span>{{else if .IsMin}}<span class="nivel-ok">a mínima</span>{{end}}{{if .Newest}}{{if or .Below .IsMin}} · {{end}}<span class="nivel-ok">a mais nova do parque</span>{{end}}{{if not (or .Below .IsMin .Newest)}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if $.Admin}}<form class="lote" method="post" action="/painel/bios/versoes/minima"><input type="hidden" name="modelo" value="{{.Key}}">
<label for="bv-min">A mínima que a casa exige</label> <select id="bv-min" name="versao"><option value="">Nenhuma</option>{{range .Versions}}{{if .Text}}<option value="{{.Text}}"{{if .IsMin}} selected{{end}}>{{.Text}}{{with .DateLabel}} ({{.}}){{end}}</option>{{end}}{{end}}</select>
<button type="submit">Gravar</button>{{with .Min}}<span class="muted">Hoje: {{.Version}}, por {{.SetBy}}.</span>{{end}}</form>{{else if .Min}}<p class="muted">Mínima: <b>{{.Min.Version}}</b>.</p>{{end}}
{{else}}<p class="muted">Nenhum computador deste modelo informou a versão.</p>{{end}}</div>{{end}}
{{if .Models}}<div class="card"><div class="card-cab"><h2>Por modelo</h2><a href="{{.CSV}}">Baixar planilha</a></div>
<div class="tabela"><table><thead><tr><th>Modelo</th><th>Computadores</th><th>Versões no parque</th><th>A resolver</th></tr></thead><tbody>
{{range .Models}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a>{{with .Min}}<br><small class="muted">mínima: {{.Version}}</small>{{end}}</td><td class="num">{{.N}}</td>
<td>{{if .Versions}}{{range $i, $v := .Versions}}{{if lt $i 4}}{{if $i}}<br>{{end}}{{.Label}} <span class="muted">· {{.N}}{{with .DateLabel}} · {{.}}{{end}}</span>{{end}}{{end}}{{if gt (len .Versions) 4}}<br><a href="{{.Href}}">todas as {{len .Versions}}</a>{{end}}{{else}}<span class="muted">não informada</span>{{end}}</td>
<td>{{if .Below}}<span class="nivel-erro">{{.Below}} abaixo da mínima</span>{{end}}{{if .Behind}}{{if .Below}}<br>{{end}}<span class="nivel-atencao">{{.Behind}} {{if eq .Behind 1}}atrasado{{else}}atrasados{{end}}</span>{{end}}{{if not (or .Below .Behind)}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div></div>
{{else}}<div class="card"><div class="card-cab"><h2>{{or .SeeLabel "Os computadores"}}</h2><a href="{{.CSV}}">Baixar planilha</a></div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Onde</th><th>BIOS</th><th>Situação</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a>{{if .Tombo}}<br><small class="muted">tombo {{.Tombo}}</small>{{end}}{{if not $.One}}<br><small class="muted">{{.Model}}</small>{{end}}</td><td>{{.Building}}{{with .Room}}<br><small class="muted">{{.}}</small>{{end}}</td>
<td>{{or .Version "não informada"}}{{with .Date}}<br><small class="muted">{{.}}</small>{{end}}</td><td><span{{with .Class}} class="{{.}}"{{end}}>{{.Label}}</span></td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}: baixe a planilha para ver todos.</p>{{end}}
{{else}}<p class="vazio">Nenhum computador nesta situação.</p>{{end}}</div>{{end}}{{end}}
{{template "fim" .}}`))
}
