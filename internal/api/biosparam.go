package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosplain"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/texto"
)

// Um parâmetro da BIOS em vários computadores (docs/bios-config.md, seção 13): escolher a configuração, ver como ela está no parque, e levar um valor a um prédio, a um
// modelo ou a todos. As de risco alto só se consultam aqui: mudar continua uma a uma.

const biosParamURL = "/painel/bios/parametros"

type biosParamName struct {
	Key, Title, Name string
	N                int
	Risk             bool
}

type biosParamTopic struct {
	Title string
	Rows  []biosParamName
}

// biosParamTopics: as configurações que o patchd pode mudar, e em quantos computadores cada uma aparece.
func biosParamTopics(names map[string]int) (out []biosParamTopic) {
	byKey := map[string]*biosParamName{}
	topicOf := map[string]string{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		rule, ok := biosconfig.Lookup(name)
		if !ok {
			continue
		}
		k := biosconfig.Norm(name)
		if byKey[k] == nil {
			byKey[k] = &biosParamName{Key: k, Title: biosplain.Title(name), Name: name, Risk: rule.Risk}
			topicOf[k] = categoryTopic[rule.Category]
			if e, ok := biosplain.Describe(name); ok {
				topicOf[k] = e.Topic
			}
		}
		byKey[k].N += names[name]
	}
	for _, topic := range biosplain.Topics {
		t := biosParamTopic{Title: topic}
		for k, p := range byKey {
			if topicOf[k] == topic {
				t.Rows = append(t.Rows, *p)
			}
		}
		slices.SortFunc(t.Rows, func(x, y biosParamName) int {
			return cmp.Or(compareText(x.Title, y.Title), cmp.Compare(y.N, x.N), cmp.Compare(x.Key, y.Key))
		})
		if len(t.Rows) > 0 {
			out = append(out, t)
		}
	}
	return out
}

// biosParamPeer é um computador que tem a configuração.
type biosParamPeer struct {
	plan             stdPlan
	modelKey, model  string
	name, value, now string // o nome e o valor que a BIOS dele usa; now: o valor em palavras
}

type biosParam struct {
	key, name, title, help, note string
	risk                         bool
	peers                        []biosParamPeer
	values                       []string // os valores que alguma BIOS aceita, na ordem dela
}

// loadBIOSParam lê uma configuração no parque inteiro. Falso: ninguém a tem, ou o patchd não a muda.
func (a *api) loadBIOSParam(ctx context.Context, key string) (p biosParam, ok bool, err error) {
	if key == "" || len(key) > 120 {
		return p, false, nil
	}
	fleet, err := a.store.BIOSFleetSettings(ctx, "^"+regexp.QuoteMeta(key)+"$", biosstd.NormStrip)
	if err != nil {
		return p, false, err
	}
	p.key = key
	for _, st := range fleet { // o mesmo parâmetro pode vir escrito de mais de um jeito: mostra sempre o mesmo
		for _, s := range st.Settings {
			if rule, ok := biosconfig.Lookup(s.Name); ok && biosconfig.Norm(s.Name) == key && (p.name == "" || s.Name < p.name) {
				p.name, p.title, p.risk, p.note = s.Name, biosplain.Title(s.Name), rule.Risk, rule.Note
				if e, ok := biosplain.Describe(s.Name); ok {
					p.help = e.Help
				}
			}
		}
	}
	if p.name == "" {
		return p, false, nil
	}
	plans, _, err := a.biosFleetPlans(ctx)
	if err != nil {
		return p, false, err
	}
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return p, false, err
	}
	now, seen := a.now(), map[string]bool{}
	for _, l := range plans {
		st := fleet[l.row.MachineID]
		if len(st.Settings) == 0 {
			continue
		}
		s := st.Settings[0]
		x := biosParamPeer{plan: newStdPlan(l, st, now), name: s.Name, value: s.Value, now: biosplain.Value(s.Name, s.Value)}
		x.modelKey, x.model, _ = biosver.Model(hw[l.row.MachineID].Manufacturer, hw[l.row.MachineID].Model)
		if rule, ok := biosconfig.Editable(s); ok {
			for _, c := range rule.Choices(s) {
				if n := biosconfig.Norm(c); !seen[n] {
					seen[n] = true
					p.values = append(p.values, c)
				}
			}
		}
		p.peers = append(p.peers, x)
	}
	return p, true, nil
}

type biosParamForm struct {
	To, Building, Model string // To: o valor pedido, normalizado
	Limit               int
}

func parseBIOSParam(p biosParam, q url.Values) biosParamForm {
	f := biosParamForm{Building: loteBuilding(q), Limit: 1}
	for _, v := range p.values {
		if n := biosconfig.Norm(v); n == q.Get("para") {
			f.To = n
		}
	}
	for _, x := range p.peers {
		if x.modelKey != "" && x.modelKey == q.Get("modelo") {
			f.Model = x.modelKey
		}
	}
	if n, err := strconv.Atoi(q.Get("limite")); err == nil && slices.Contains(loteSizes, n) {
		f.Limit = n
	}
	return f
}

func (f biosParamForm) values(key string) url.Values {
	q := url.Values{"cfg": {key}, "limite": {strconv.Itoa(f.Limit)}}
	for k, v := range map[string]string{"para": f.To, "predio": f.Building, "modelo": f.Model} {
		if v != "" {
			q.Set(k, v)
		}
	}
	return q
}

// pickBIOSParam escolhe quem recebe agora, e diz por que os outros ficam de fora.
func (a *api) pickBIOSParam(p biosParam, f biosParamForm) (chosen []stdTarget, out []string) {
	if f.To == "" || p.risk {
		return nil, nil
	}
	for _, x := range p.peers {
		if f.Building != "" && x.plan.lote.building != f.Building || f.Model != "" && x.modelKey != f.Model || biosconfig.Norm(x.value) == f.To {
			continue
		}
		s := x.plan.settings.Settings[0]
		ch, why := []biosconfig.Change(nil), ""
		if i := slices.IndexFunc(s.Possible, func(v string) bool { return biosconfig.Norm(v) == f.To }); i >= 0 {
			if c := (biosconfig.Change{Name: s.Name, Value: s.Possible[i]}); biosconfig.CheckChange(s, c) == nil {
				ch = []biosconfig.Change{c}
			}
		}
		switch {
		case ch == nil:
			why = "a BIOS dele não aceita esse valor"
		case x.plan.lote.Situation == loteBlocked:
			why = x.plan.lote.Detail
		case x.plan.waiting(ch, a.now()):
			why = "já gravado, à espera do reinício"
		case x.plan.Gate != "":
			why = x.plan.Gate
		case len(chosen) == f.Limit:
			continue // fica para o próximo lote
		}
		if why != "" {
			out = append(out, cmp.Or(x.plan.lote.row.Hostname, short(x.plan.lote.row.MachineID))+": "+why)
			continue
		}
		chosen = append(chosen, stdTarget{plan: x.plan, changes: ch})
	}
	return chosen, out
}

type biosParamValue struct {
	Text, Raw, Href string
	N               int
	Active          bool
}

type biosParamView struct {
	pageBase
	NoJobs                            bool
	Topics                            []biosParamTopic
	Key, ParamTitle, Name, Help, Note string
	Risk                              bool
	N                                 int
	Values                            []biosParamValue
	To, Models, Buildings, Sizes      []loteOption
	Checking                          bool
	Selected, More, OutN, ListX       int
	Digest                            string
	Hidden                            []loteHidden
	Preview, List                     []stdMachineRow
	Listing                           string
	Out                               []string
	MinReason, MaxReason              int
}

// biosParamPage: GET /painel/bios/parametros (cfg; ver; para, predio, modelo e limite, para o lote).
func (a *api) biosParamPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	ctx, q := r.Context(), r.URL.Query()
	v := biosParamView{pageBase: a.baseFor(ctx, s, "Um parâmetro em vários", "bios"), NoJobs: a.jobKey == nil, MinReason: minReasonLength, MaxReason: maxReasonLength}
	if n, err := strconv.Atoi(q.Get("feitas")); err == nil {
		v.Flash = "Alteração pedida para " + count(n, "computador", "computadores") + ". Cada um grava no próximo contato, e vale quando ele reiniciar."
		if sk, _ := strconv.Atoi(q.Get("puladas")); sk > 0 {
			v.Flash += fmt.Sprintf(" %d ficaram de fora: o motivo está no log do servidor.", sk)
		}
	}
	v.Error = biosLoteErrors()[q.Get("erro")]
	key := q.Get("cfg")
	if key == "" {
		names, err := a.store.BIOSSettingNames(ctx)
		if err != nil {
			a.internalError(w, r, "ler as configurações da BIOS do parque", err)
			return
		}
		v.Topics = biosParamTopics(names)
		a.render(w, r, http.StatusOK, "bios-parametros", v)
		return
	}
	p, ok, err := a.loadBIOSParam(ctx, key)
	if err != nil {
		a.internalError(w, r, "ler uma configuração da BIOS no parque", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	f := parseBIOSParam(p, q)
	v.Key, v.ParamTitle, v.Name, v.Help, v.Note, v.Risk, v.N = p.key, p.title, p.name, p.help, p.note, p.risk, len(p.peers)
	// Como está no parque: quantos em cada valor, e, no escolhido, quais.
	at, models, buildings := map[string]int{}, map[string]string{}, map[string]bool{}
	for _, x := range p.peers {
		n := biosconfig.Norm(x.value)
		if _, ok := at[n]; !ok {
			at[n] = len(v.Values)
			v.Values = append(v.Values, biosParamValue{Text: x.now, Raw: x.value, Href: biosParamURL + "?" + url.Values{"cfg": {key}, "ver": {n}}.Encode() + "#lista", Active: q.Has("ver") && q.Get("ver") == n})
		}
		v.Values[at[n]].N++
		if x.modelKey != "" {
			models[x.modelKey] = x.model
		}
		if x.plan.lote.building != "" {
			buildings[x.plan.lote.building] = true
		}
		if i := at[n]; v.Values[i].Active {
			v.Listing = v.Values[i].Text
			if len(v.List) == loteListRows {
				v.ListX++
				continue
			}
			v.List = append(v.List, stdMachineRow{ID: x.plan.lote.row.MachineID, Name: cmp.Or(x.plan.lote.row.Hostname, short(x.plan.lote.row.MachineID)), Vendor: dash(x.model), Building: dash(texto.PlaceName(x.plan.lote.building))})
		}
	}
	slices.SortStableFunc(v.Values, func(x, y biosParamValue) int { return cmp.Compare(y.N, x.N) })
	for _, c := range p.values {
		text := biosplain.Value(p.name, c)
		if text != c {
			text += " (" + c + ")"
		}
		v.To = append(v.To, loteOption{Value: biosconfig.Norm(c), Label: text, Selected: biosconfig.Norm(c) == f.To})
	}
	v.Buildings, v.Sizes = loteBuildingOptions(buildings, f.Building), sizeOptions(f.Limit)
	v.Models = []loteOption{{Value: "", Label: "todos os modelos", Selected: f.Model == ""}}
	for _, k := range slices.SortedFunc(maps.Keys(models), func(x, y string) int { return compareText(models[x], models[y]) }) {
		v.Models = append(v.Models, loteOption{Value: k, Label: models[k], Selected: k == f.Model})
	}
	if f.To != "" && !p.risk {
		chosen, out := a.pickBIOSParam(p, f)
		v.Checking, v.Selected, v.Digest, v.OutN = true, len(chosen), stdDigest(chosen), len(out)
		v.Out = out[:min(len(out), lotePreviewRows)]
		for k, vals := range f.values(p.key) {
			v.Hidden = append(v.Hidden, loteHidden{k, vals[0]})
		}
		slices.SortFunc(v.Hidden, func(x, y loteHidden) int { return cmp.Compare(x.Name, y.Name) })
		for _, t := range chosen[:min(len(chosen), lotePreviewRows)] {
			c, old := t.changes[0], t.plan.settings.Settings[0].Value
			v.Preview = append(v.Preview, stdMachineRow{ID: t.plan.lote.row.MachineID, Name: cmp.Or(t.plan.lote.row.Hostname, short(t.plan.lote.row.MachineID)), Building: dash(texto.PlaceName(t.plan.lote.building)),
				Changes: []string{biosplain.Value(c.Name, old) + " → " + biosplain.Value(c.Name, c.Value)}})
		}
		v.More = len(chosen) - len(v.Preview)
	}
	a.render(w, r, http.StatusOK, "bios-parametros", v)
}

// biosParamAction: POST /painel/bios/parametros.
func (a *api) biosParamAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	p, ok, err := a.loadBIOSParam(r.Context(), r.PostFormValue("cfg"))
	if err != nil {
		a.internalError(w, r, "ler uma configuração da BIOS no parque", err)
		return
	}
	if !ok {
		http.NotFound(w, r)
		return
	}
	f := parseBIOSParam(p, r.PostForm)
	back := func(why string) {
		q := f.values(p.key)
		q.Set("erro", why)
		http.Redirect(w, r, biosParamURL+"?"+q.Encode(), http.StatusSeeOther)
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	chosen, _ := a.pickBIOSParam(p, f)
	switch n := len([]rune(reason)); {
	case a.jobKey == nil:
		back("sem-jobs")
		return
	case len(chosen) == 0:
		back("vazio")
		return
	case n < minReasonLength || n > maxReasonLength:
		back("motivo")
		return
	case stdDigest(chosen) != r.PostFormValue("lista"):
		back("mudou")
		return
	}
	scope := loteBuildingText(f.Building)
	if i := slices.IndexFunc(p.peers, func(x biosParamPeer) bool { return f.Model != "" && x.modelKey == f.Model }); i >= 0 {
		scope += ", modelo " + p.peers[i].model
	}
	what := fmt.Sprintf("%s = %s · %s · conferência %s", p.name, chosen[0].changes[0].Value, scope, stdDigest(chosen))
	done, skipped, err := a.sendBIOSLote(r, s, "bios.parametro.lote", "um parâmetro em vários", what, reason, chosen)
	if err != nil {
		back("auditoria")
		return
	}
	http.Redirect(w, r, biosParamURL+"?cfg="+url.QueryEscape(p.key)+"&feitas="+strconv.Itoa(done)+"&puladas="+strconv.Itoa(skipped), http.StatusSeeOther)
}

func init() {
	template.Must(pages.New("bios-parametros").Parse(`{{template "topo" .}}
{{if not .Key}}<h1>Mudar um parâmetro em vários computadores</h1>
<p class="muted">Escolha a configuração. A página seguinte mostra como ela está no parque, e deixa mudar por prédio ou por modelo.</p>
{{range .Topics}}<div class="card"><div class="card-cab"><h2>{{.Title}}</h2></div><div class="tabela"><table><thead><tr><th>Configuração</th><th>Computadores</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/bios/parametros?cfg={{.Key}}"><b>{{.Title}}</b></a>{{if ne .Title .Name}}<br><small class="muted">na BIOS: {{.Name}}</small>{{end}}{{if .Risk}}<br><small class="nivel-atencao">cuidado: mudar, só uma a uma</small>{{end}}</td><td class="num">{{.N}}</td></tr>{{end}}</tbody></table></div></div>
{{else}}<p class="vazio"><strong>Nenhuma configuração lida ainda</strong>Ela vem no inventário dos computadores HP, Dell e Lenovo com Windows.</p>{{end}}
{{else}}<p><a href="/painel/bios/parametros">← Todas as configurações</a></p>
<h1>{{.ParamTitle}}</h1>
<p class="muted">{{with .Help}}{{.}} {{end}}{{if ne .ParamTitle .Name}}Na BIOS: <b>{{.Name}}</b>.{{end}}</p>
<div class="card"><div class="card-cab"><h2>Como está no parque</h2><span class="muted">{{.N}} {{if eq .N 1}}computador{{else}}computadores{{end}} com esta configuração</span></div>
<div class="tabela"><table><thead><tr><th>Valor</th><th>Computadores</th></tr></thead><tbody>{{range .Values}}<tr><td><a href="{{.Href}}"{{if .Active}} aria-current="true"{{end}}><b>{{or .Text "sem valor"}}</b></a>{{if ne .Text .Raw}}<br><small class="muted">{{.Raw}}</small>{{end}}</td><td class="num">{{.N}}</td></tr>{{end}}</tbody></table></div></div>
{{if .Risk}}<p class="aviso atencao">Esta configuração só muda uma a uma, na aba <b>BIOS</b> de cada computador{{with .Note}}: {{.}}{{end}}. Um engano em lote aqui custaria uma visita a cada um. Clique num valor para ver quais são.</p>
{{else if .To}}<div class="card" id="lote"><div class="card-cab"><h2>Mudar</h2></div>
<form class="lote" method="get" action="/painel/bios/parametros#lote"><input type="hidden" name="cfg" value="{{.Key}}"><label>Para <select name="para" required><option value="">escolha</option>{{range .To}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<label>Modelo <select name="modelo">{{range .Models}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<label>Prédio <select name="predio">{{range .Buildings}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<label>Quantos agora <select name="limite">{{range .Sizes}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label>
<button class="sec" type="submit">Conferir</button><span class="muted">Nada é enviado ainda.</span></form>
{{if .Checking}}{{if .Preview}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Prédio</th><th>O que muda</th></tr></thead><tbody>
{{range .Preview}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a></td><td>{{.Building}}</td><td>{{range .Changes}}{{.}}{{end}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}, na ordem do nome.</p>{{end}}
{{if .NoJobs}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a alteração vai como job assinado.</p>{{else}}<form class="lote" method="post" action="/painel/bios/parametros" autocomplete="off">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="lista" value="{{.Digest}}">
<label for="bp-motivo">Motivo</label><input id="bp-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="chamado, ordem de serviço..."> <button type="submit">Aplicar em {{.Selected}}</button>
<span class="muted">Cada um confere na própria BIOS, grava com a senha da guarda, e passa a valer quando reiniciar.</span></form>{{end}}
{{else}}<p class="muted">Nenhum computador recebe agora: todos já estão assim, ou o motivo está abaixo.</p>{{end}}
{{if .OutN}}<details{{if not .Preview}} open{{end}}><summary>{{.OutN}} {{if eq .OutN 1}}não entra{{else}}não entram{{end}} agora</summary><ul>{{range .Out}}<li>{{.}}</li>{{end}}</ul></details>{{end}}{{end}}</div>{{end}}
{{if .Listing}}<div class="card" id="lista"><div class="card-cab"><h2>Com {{.Listing}}</h2></div><div class="tabela"><table><thead><tr><th>Computador</th><th>Modelo</th><th>Prédio</th></tr></thead><tbody>
{{range .List}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a></td><td>{{.Vendor}}</td><td>{{.Building}}</td></tr>{{end}}</tbody></table></div>{{if .ListX}}<p class="muted">E mais {{.ListX}}, na ordem do nome.</p>{{end}}</div>{{end}}{{end}}
{{template "fim" .}}`))
}
