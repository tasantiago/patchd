package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/biosconfig"
	"github.com/tasantiago/patchd/internal/biosplain"
	"github.com/tasantiago/patchd/internal/biosstd"
	"github.com/tasantiago/patchd/internal/biosver"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Deixar os iguais com a BIOS de um computador (docs/bios-config.md, seção 12). O técnico acerta um na mão, confere, e leva o que mudou aos outros do mesmo modelo. Só vão
// as configurações da lista fechada que não têm risco alto: as outras continuam uma a uma, na tela de cada computador.

type biosEqualRow struct {
	Key                string // o nome normalizado, no formulário
	Name, Title, Value string
	Others             []string // "Desligado, em 12"
	Differ             int
	Checked            bool
}

type biosEqualView struct {
	pageBase
	ID, Machine, Model string
	NoJobs             bool
	Equals             int // do mesmo modelo, com a BIOS lida
	Same               int // configurações iguais em todos
	Rows               []biosEqualRow
	Sizes              []loteOption
	Chosen             bool
	Selected, More     int
	Digest             string
	Hidden             []loteHidden
	Preview            []stdMachineRow
	Out                []string // quem precisa e não entra agora, com o motivo
	OutN               int
	MinReason          int
	MaxReason          int
}

// biosEqual é o que se sabe para comparar um computador com os iguais.
type biosEqual struct {
	name, model string
	settings    []protocol.BIOSSetting // as que podem ser levadas, como estão no computador modelo
	peers       []stdPlan
}

func biosEqualPath(id string) string { return machinePath(id) + "/bios/iguais" }

// loadBIOSEqual lê o modelo e os iguais. found falso: a máquina não existe.
func (a *api) loadBIOSEqual(ctx context.Context, id string) (e biosEqual, found bool, err error) {
	inv, found, err := a.store.LatestInventory(ctx, id)
	if err != nil || !found {
		return e, false, err
	}
	e.name = cmp.Or(inv.OS.Hostname, short(id))
	if inv.Hardware == nil || inv.Hardware.Firmware == nil {
		return e, true, nil
	}
	key, name, ok := biosver.Model(inv.Hardware.Manufacturer, inv.Hardware.Model)
	if !ok {
		return e, true, nil
	}
	e.model = name
	var names []string
	for _, s := range inv.Hardware.Firmware.Settings {
		if rule, ok := biosconfig.Editable(s); ok && !rule.Risk && biosconfig.CheckChange(s, biosconfig.Change{Name: s.Name, Value: s.Value}) == nil {
			e.settings = append(e.settings, s)
			names = append(names, regexp.QuoteMeta(biosconfig.Norm(s.Name)))
		}
	}
	if len(e.settings) == 0 {
		return e, true, nil
	}
	hw, err := a.store.FleetHardware(ctx)
	if err != nil {
		return e, true, err
	}
	plans, _, err := a.biosFleetPlans(ctx)
	if err != nil {
		return e, true, err
	}
	fleet, err := a.store.BIOSFleetSettings(ctx, "^("+strings.Join(names, "|")+")$", biosstd.NormStrip)
	if err != nil {
		return e, true, err
	}
	now := a.now()
	for _, p := range plans {
		m := p.row.MachineID
		if k, _, ok := biosver.Model(hw[m].Manufacturer, hw[m].Model); !ok || k != key || m == id || !fleet[m].Read {
			continue
		}
		e.peers = append(e.peers, newStdPlan(p, fleet[m], now))
	}
	return e, true, nil
}

// diff: o que falta mudar num igual para ele ficar como o modelo, entre as configurações pedidas. O nome tem de ser o mesmo, e o valor, aceito por ele.
func (e biosEqual) diff(p stdPlan, keys []string) (out []biosconfig.Change) {
	for _, s := range e.settings {
		if keys != nil && !slices.Contains(keys, biosconfig.Norm(s.Name)) {
			continue
		}
		for _, o := range p.settings.Settings {
			if c := (biosconfig.Change{Name: o.Name, Value: s.Value}); o.Name == s.Name && o.Value != s.Value && biosconfig.CheckChange(o, c) == nil {
				out = append(out, c)
			}
		}
	}
	return out
}

// waiting: o último job dele já gravou tudo isso, e falta reiniciar.
func (p stdPlan) waiting(ch []biosconfig.Change, now time.Time) bool {
	if p.settings.LastState != jobs.StateDone || p.settings.LastFinished == nil || now.Sub(*p.settings.LastFinished) >= stdRebootWindow {
		return false
	}
	last, err := jobPayloadBIOSSettings(p.settings.LastPayload)
	if err != nil {
		return false
	}
	done := map[string]string{}
	for _, c := range last.Changes {
		done[c.Name] = c.Value
	}
	return madeOf(done, ch)
}

// pick escolhe quem recebe agora, e diz por que os outros ficam de fora.
func (a *api) pickBIOSEqual(e biosEqual, keys []string, limit int) (chosen []stdTarget, out []string) {
	if len(keys) == 0 {
		return nil, nil
	}
	for _, p := range e.peers {
		ch := e.diff(p, keys)
		if len(ch) == 0 {
			continue
		}
		name := cmp.Or(p.lote.row.Hostname, short(p.lote.row.MachineID))
		why := ""
		switch {
		case p.lote.Situation == loteBlocked:
			why = p.lote.Detail
		case p.Gate != "":
			why = p.Gate
		case p.waiting(ch, a.now()):
			why = "já gravado, à espera do reinício"
		case len(ch) > biosconfig.MaxChanges:
			why = fmt.Sprintf("são %d mudanças, e um pedido leva até %d: marque menos configurações", len(ch), biosconfig.MaxChanges)
		case len(chosen) == limit:
			continue // fica para o próximo lote
		}
		if why != "" {
			out = append(out, name+": "+why)
			continue
		}
		chosen = append(chosen, stdTarget{plan: p, changes: ch})
	}
	return chosen, out
}

type biosEqualForm struct {
	Keys  []string
	Limit int
}

func parseBIOSEqual(e biosEqual, q url.Values) biosEqualForm {
	f := biosEqualForm{Limit: 1}
	for _, s := range e.settings {
		if k := biosconfig.Norm(s.Name); slices.Contains(q["cfg"], k) && !slices.Contains(f.Keys, k) {
			f.Keys = append(f.Keys, k)
		}
	}
	if n, err := strconv.Atoi(q.Get("limite")); err == nil && slices.Contains(loteSizes, n) {
		f.Limit = n
	}
	return f
}

func (f biosEqualForm) values() url.Values {
	return url.Values{"cfg": f.Keys, "limite": {strconv.Itoa(f.Limit)}}
}

// biosEqualPage: GET /painel/maquinas/{id}/bios/iguais.
func (a *api) biosEqualPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	e, found, err := a.loadBIOSEqual(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "comparar a BIOS com a dos iguais", err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	q := r.URL.Query()
	f := parseBIOSEqual(e, q)
	v := biosEqualView{pageBase: a.baseFor(r.Context(), s, "BIOS dos iguais", "inventario"), ID: id, Machine: e.name, Model: e.model, NoJobs: a.jobKey == nil, Equals: len(e.peers),
		MinReason: minReasonLength, MaxReason: maxReasonLength}
	if n, err := strconv.Atoi(q.Get("feitas")); err == nil {
		v.Flash = "Alteração pedida para " + count(n, "computador", "computadores") + ". Cada um grava no próximo contato, e vale quando ele reiniciar."
		if sk, _ := strconv.Atoi(q.Get("puladas")); sk > 0 {
			v.Flash += fmt.Sprintf(" %d ficaram de fora: o motivo está no log do servidor.", sk)
		}
	}
	v.Error = map[string]string{
		"sem-jobs":  "O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a alteração vai como job assinado.",
		"vazio":     "Nenhum computador neste lote: marque ao menos uma configuração.",
		"motivo":    fmt.Sprintf("Informe o motivo (de %d a %d caracteres): o chamado ou a ordem de serviço.", minReasonLength, maxReasonLength),
		"mudou":     "A lista mudou desde a conferência. Confira de novo e repita o pedido.",
		"auditoria": "A trilha de auditoria não gravou: nada foi enviado.",
	}[q.Get("erro")]
	for _, st := range e.settings {
		row := biosEqualRow{Key: biosconfig.Norm(st.Name), Name: st.Name, Title: biosplain.Title(st.Name), Value: biosplain.Value(st.Name, st.Value)}
		row.Checked = slices.Contains(f.Keys, row.Key)
		vals := map[string]int{}
		for _, p := range e.peers {
			for _, o := range p.settings.Settings {
				if o.Name == st.Name && o.Value != st.Value {
					vals[biosplain.Value(o.Name, o.Value)]++
					row.Differ++
				}
			}
		}
		if row.Differ == 0 {
			v.Same++
			continue
		}
		for val, n := range vals {
			row.Others = append(row.Others, fmt.Sprintf("%s, em %d", val, n))
		}
		slices.Sort(row.Others)
		v.Rows = append(v.Rows, row)
	}
	slices.SortStableFunc(v.Rows, func(x, y biosEqualRow) int { return cmp.Compare(y.Differ, x.Differ) })
	for _, n := range loteSizes {
		label := strconv.Itoa(n) + " computadores"
		if n == 1 {
			label = "1 computador (comece assim)"
		}
		v.Sizes = append(v.Sizes, loteOption{Value: strconv.Itoa(n), Label: label, Selected: f.Limit == n})
	}
	if len(f.Keys) > 0 {
		chosen, out := a.pickBIOSEqual(e, f.Keys, f.Limit)
		v.Chosen, v.Selected, v.Digest, v.OutN = true, len(chosen), stdDigest(chosen), len(out)
		v.Out = out[:min(len(out), lotePreviewRows)]
		for _, k := range f.Keys {
			v.Hidden = append(v.Hidden, loteHidden{"cfg", k})
		}
		v.Hidden = append(v.Hidden, loteHidden{"limite", strconv.Itoa(f.Limit)})
		for _, t := range chosen[:min(len(chosen), lotePreviewRows)] {
			row := stdMachineRow{ID: t.plan.lote.row.MachineID, Name: cmp.Or(t.plan.lote.row.Hostname, short(t.plan.lote.row.MachineID)), Building: dash(texto.PlaceName(t.plan.lote.building))}
			for _, c := range t.changes {
				for _, o := range t.plan.settings.Settings {
					if o.Name == c.Name {
						row.Changes = append(row.Changes, fmt.Sprintf("%s: %s → %s", biosplain.Title(c.Name), biosplain.Value(c.Name, o.Value), biosplain.Value(c.Name, c.Value)))
					}
				}
			}
			v.Preview = append(v.Preview, row)
		}
		v.More = len(chosen) - len(v.Preview)
	}
	a.render(w, r, http.StatusOK, "bios-iguais", v)
}

// biosEqualAction: POST /painel/maquinas/{id}/bios/iguais.
func (a *api) biosEqualAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id := r.PathValue("id")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	e, found, err := a.loadBIOSEqual(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "comparar a BIOS com a dos iguais", err)
		return
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	f := parseBIOSEqual(e, r.PostForm)
	back := func(why string) {
		q := f.values()
		q.Set("erro", why)
		http.Redirect(w, r, biosEqualPath(id)+"?"+q.Encode(), http.StatusSeeOther)
	}
	reason := strings.Join(strings.Fields(r.PostFormValue("motivo")), " ")
	chosen, _ := a.pickBIOSEqual(e, f.Keys, f.Limit)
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
	var titles []string
	for _, st := range e.settings {
		if slices.Contains(f.Keys, biosconfig.Norm(st.Name)) {
			titles = append(titles, st.Name+" = "+st.Value)
		}
	}
	done, skipped, err := a.sendBIOSLote(r, s, "bios.iguais.lote", "como a BIOS do "+e.name, fmt.Sprintf("%s, como o %s (%s) · conferência %s", strings.Join(titles, "; "), e.name, e.model, stdDigest(chosen)), reason, chosen)
	if err != nil {
		back("auditoria")
		return
	}
	http.Redirect(w, r, biosEqualPath(id)+"?feitas="+strconv.Itoa(done)+"&puladas="+strconv.Itoa(skipped), http.StatusSeeOther)
}

func init() {
	template.Must(pages.New("bios-iguais").Parse(`{{template "topo" .}}
<p><a href="/painel/maquinas/{{.ID}}?aba=bios">← BIOS do {{.Machine}}</a></p>
<h1>Deixar os iguais com a BIOS do {{.Machine}}</h1>
{{if not .Model}}<p class="vazio"><strong>Não dá para comparar</strong>O inventário deste computador não diz o modelo, ou não traz as configurações da BIOS.</p>
{{else}}<p class="muted">{{.Model}}. {{if .Equals}}{{.Equals}} {{if eq .Equals 1}}computador igual{{else}}computadores iguais{{end}} no parque. As configurações de risco alto (Secure Boot, virtualização, Wi-Fi, portas USB) não vão em lote.{{else}}Nenhum outro deste modelo, com a BIOS lida, no parque.{{end}}</p>
{{if .Equals}}{{if .Rows}}<form class="card" method="get" action="/painel/maquinas/{{.ID}}/bios/iguais"><div class="card-cab"><h2>1. O que levar</h2>{{if .Same}}<span class="muted">{{.Same}} já {{if eq .Same 1}}é igual{{else}}são iguais{{end}} em todos</span>{{end}}</div>
<div class="tabela"><table><thead><tr><th>Levar</th><th>Configuração</th><th>Neste</th><th>Nos outros</th></tr></thead><tbody>
{{range .Rows}}<tr><td><input type="checkbox" name="cfg" value="{{.Key}}" id="c-{{.Key}}"{{if .Checked}} checked{{end}}></td><td><label for="c-{{.Key}}"><b>{{.Title}}</b></label>{{if ne .Title .Name}}<br><small class="muted">na BIOS: {{.Name}}</small>{{end}}</td><td>{{.Value}}</td><td>{{range $i, $o := .Others}}{{if $i}}<br>{{end}}{{$o}}{{end}}</td></tr>{{end}}</tbody></table></div>
<div class="lote"><label>Quantos agora <select name="limite">{{range .Sizes}}<option value="{{.Value}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select></label><button type="submit">Conferir</button><span class="muted">Nada é enviado ainda.</span></div></form>
{{else}}<p class="vazio"><strong>Já estão iguais</strong>Nas configurações que o patchd pode levar em lote, os {{.Equals}} estão como este.</p>{{end}}{{end}}
{{if .Chosen}}<div class="card" id="conferencia"><div class="card-cab"><h2>2. Confira e envie</h2><span class="muted">{{.Selected}} {{if eq .Selected 1}}computador{{else}}computadores{{end}}</span></div>
{{if .Preview}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Prédio</th><th>O que muda</th></tr></thead><tbody>
{{range .Preview}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=bios">{{.Name}}</a></td><td>{{.Building}}</td><td>{{range $i, $c := .Changes}}{{if $i}}<br>{{end}}{{$c}}{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">E mais {{.More}}, na ordem do nome.</p>{{end}}
{{if .NoJobs}}<p class="aviso atencao">O servidor está sem a chave de jobs (PATCHD_JOB_SIGNING_KEY_FILE): a alteração vai como job assinado.</p>{{else}}<form class="lote" method="post" action="/painel/maquinas/{{.ID}}/bios/iguais" autocomplete="off">{{range .Hidden}}<input type="hidden" name="{{.Name}}" value="{{.Value}}">{{end}}<input type="hidden" name="lista" value="{{.Digest}}">
<label for="bi-motivo">Motivo</label><input id="bi-motivo" name="motivo" required minlength="{{.MinReason}}" maxlength="{{.MaxReason}}" placeholder="chamado, ordem de serviço...">
<button type="submit">Aplicar em {{.Selected}}</button><span class="muted">Cada um grava no próximo contato, e vale quando reiniciar.</span></form>{{end}}
{{else}}<p class="muted">Nenhum computador para receber agora.</p>{{end}}
{{if .Out}}<details class="pv-mais"><summary>{{.OutN}} {{if eq .OutN 1}}fica{{else}}ficam{{end}} de fora agora</summary><ul>{{range .Out}}<li>{{.}}</li>{{end}}</ul></details>{{end}}</div>{{end}}{{end}}
{{template "fim" .}}`))
}
