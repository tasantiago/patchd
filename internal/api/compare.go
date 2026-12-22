package api

import (
	"cmp"
	"context"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/compare"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// "No do colega funciona" (docs/comparar.md): o que há de diferente entre dois computadores, com o que o
// servidor já sabe dos dois.

const maxCompareRows = 12

type compareSide struct{ ID, Name, User, Local, OS, Model, Seen, Href string }

type compareView struct {
	pageBase
	A, B      *compareSide
	Q         string
	Rows      []compareSide // os achados na busca, ou os parecidos
	Found     bool          // Rows veio da busca
	Swap      string
	Sections  []compare.Section
	Different bool // sistemas diferentes: quase tudo difere
	Total     int
}

func (a *api) compareSideOf(e equip) compareSide {
	_, seen := a.presence(e)
	return compareSide{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), User: strings.Join(whoUses(e), ", "), Local: e.localText(), OS: e.OS, Model: strings.TrimSpace(e.Manufacturer + " " + e.Model), Seen: seen}
}

// alike: os computadores que mais se parecem com e: mesmo modelo, mesmo prédio, ligados.
func (a *api) alike(all []equip, e equip) []equip {
	score := func(o equip) (n int) {
		if o.OS == e.OS {
			n += 2
		}
		if o.Model != "" && o.Model == e.Model {
			n += 4
		}
		if o.Asset.Building != "" && o.Asset.Building == e.Asset.Building {
			n += 2
		}
		if on, _ := a.presence(o); on {
			n++
		}
		return n
	}
	out := slices.DeleteFunc(slices.Clone(all), func(o equip) bool { return o.ID == e.ID || osFamily(o.OS) != osFamily(e.OS) })
	slices.SortStableFunc(out, func(x, y equip) int { return cmp.Or(cmp.Compare(score(y), score(x)), cmp.Compare(x.Name, y.Name)) })
	return out[:min(len(out), maxCompareRows)]
}

func (a *api) compareData(ctx context.Context, e equip) (s compare.Side, err error) {
	s.Agent = e.Agent
	if s.Inventory, _, err = a.store.LatestInventory(ctx, e.ID); err != nil {
		return s, err
	}
	scan, ok, err := a.store.LatestScan(ctx, e.ID)
	if err != nil {
		return s, err
	}
	if ok {
		s.Scan = &scan
	}
	st, _, err := a.store.HostState(ctx, e.ID)
	if err != nil {
		return s, err
	}
	s.State = st.State
	p, ok, err := a.store.Posture(ctx, e.ID)
	if err != nil {
		return s, err
	}
	if ok {
		s.Checks = []compare.Check{}
		for _, x := range posture.Evaluate(p.Data, postureMachine(p.Data.OS, s.Inventory.Hardware), a.posturePolicy()) {
			s.Checks = append(s.Checks, compare.Check{Label: x.Check.Label, Result: strings.TrimSuffix(x.Level.Label()+": "+x.Detail, ": ")})
		}
	}
	return s, nil
}

// comparePage: GET /painel/comparar?a=ID&b=ID, ou &q= para achar o segundo.
func (a *api) comparePage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	v := compareView{pageBase: a.base(r, "Comparar computadores", "inventario"), Q: strings.TrimSpace(texto.Clip(q.Get("q"), maxSearchLen))}
	all, err := a.fleetEquip(ctx)
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	find := func(id string) (equip, bool) {
		i := slices.IndexFunc(all, func(e equip) bool { return id != "" && e.ID == id })
		if i < 0 {
			return equip{}, false
		}
		return all[i], true
	}
	ea, okA := find(q.Get("a"))
	eb, okB := find(q.Get("b"))
	if q.Get("a") != "" && !okA || q.Get("b") != "" && !okB {
		http.NotFound(w, r)
		return
	}
	href := func(x, y string) string { return "/painel/comparar?" + url.Values{"a": {x}, "b": {y}}.Encode() }
	if okA {
		x := a.compareSideOf(ea)
		v.A = &x
	}
	if !okA || !okB || ea.ID == eb.ID {
		var list []equip
		if v.Found = v.Q != ""; v.Found {
			for _, e := range all {
				if e.ID != ea.ID && slices.ContainsFunc(e.Users, func(u protocol.LoggedUser) bool { return helpdesk.Matches(v.Q, u.DisplayName, u.Account) }) {
					list = append(list, e)
				}
			}
			for _, e := range filterEquip(all, equipQuery{Field: "todos", Q: v.Q}) {
				if e.ID != ea.ID && !slices.ContainsFunc(list, func(o equip) bool { return o.ID == e.ID }) {
					list = append(list, e)
				}
			}
			list = list[:min(len(list), maxCompareRows)]
		} else if okA {
			list = a.alike(all, ea)
		}
		for _, e := range list {
			x := a.compareSideOf(e)
			if x.Href = "/painel/comparar?" + (url.Values{"a": {e.ID}}).Encode(); okA {
				x.Href = href(ea.ID, e.ID)
			}
			v.Rows = append(v.Rows, x)
		}
		a.render(w, r, http.StatusOK, "comparar", v)
		return
	}
	y := a.compareSideOf(eb)
	v.B, v.Swap, v.Different = &y, href(eb.ID, ea.ID), osFamily(ea.OS) != osFamily(eb.OS)
	da, err := a.compareData(ctx, ea)
	if err != nil {
		a.internalError(w, r, "ler o primeiro computador", err)
		return
	}
	db, err := a.compareData(ctx, eb)
	if err != nil {
		a.internalError(w, r, "ler o segundo computador", err)
		return
	}
	v.Sections = compare.Compare(da, db, a.now())
	for _, s := range v.Sections {
		v.Total += len(s.Rows) + s.More
	}
	a.render(w, r, http.StatusOK, "comparar", v)
}

func init() {
	template.Must(pages.New("comparar").Parse(`{{define "comparar-lado"}}<a href="/painel/maquinas/{{.ID}}"><b>{{.Name}}</b></a>{{if .User}} · {{.User}}{{end}}{{if .Local}} · {{.Local}}{{end}}<br><small class="muted">{{.OS}}{{if .Model}} · {{.Model}}{{end}} · {{.Seen}}</small>{{end}}{{template "topo" .}}
<h1>Comparar computadores</h1>
{{if .B}}<div class="card"><div class="card-cab"><h2>{{.Total}} diferença(s)</h2><span class="grupo-btn"><a class="btn" href="{{.Swap}}">Trocar os lados</a><a class="btn" href="/painel/comparar?a={{.A.ID}}">Escolher outro</a></span></div>
<div class="tabela"><table><tbody><tr><th scope="row">Com o problema</th><td>{{template "comparar-lado" .A}}</td></tr><tr><th scope="row">Onde funciona</th><td>{{template "comparar-lado" .B}}</td></tr></tbody></table></div>
<p class="muted">Só o que difere, com a última leitura de cada um. O que explica está quase sempre no alto da lista.</p></div>
{{if .Different}}<p class="aviso atencao">Os dois têm sistemas diferentes: quase tudo difere. Escolha um com o mesmo sistema.</p>{{end}}
{{range .Sections}}<div class="card"><div class="card-cab"><h2>{{.Title}}</h2>{{if .Same}}<span class="muted">{{.Same}} igual(is)</span>{{end}}</div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th></th><th>{{$.A.Name}}</th><th>{{$.B.Name}}</th></tr></thead><tbody>{{range .Rows}}<tr><td>{{.What}}</td><td>{{.A}}</td><td>{{.B}}</td></tr>{{end}}</tbody></table></div>{{if .More}}<p class="muted">E mais {{.More}}.</p>{{end}}{{else if not .Note}}<p class="vazio">Nada de diferente.</p>{{end}}{{with .Note}}<p class="muted">{{.}}</p>{{end}}</div>{{end}}
{{else}}<p class="muted">{{if .A}}O que tem o problema:{{else}}“No do colega funciona.” Escolha primeiro o computador que tem o problema.{{end}}</p>
{{with .A}}<div class="card"><p>{{template "comparar-lado" .}}</p></div><h2>Comparar com qual?</h2>{{end}}
<div class="card"><form class="busca" method="get" action="/painel/comparar">{{with .A}}<input type="hidden" name="a" value="{{.ID}}">{{end}}<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="o nome do colega, o computador, o IP" aria-label="procurar o computador" autofocus><button type="submit">Procurar</button></form>
{{if .Rows}}{{if not .Found}}<p class="muted">Os mais parecidos com ele:</p>{{end}}<div class="tabela"><table><tbody>{{range .Rows}}<tr><td>{{template "comparar-lado" .}}</td><td><a class="btn" href="{{.Href}}">É este</a></td></tr>{{end}}</tbody></table></div>{{else if .Found}}<p class="vazio"><strong>Nenhum com “{{.Q}}”</strong>Tente só o sobrenome, ou o nome do computador.</p>{{end}}</div>{{end}}
{{template "fim" .}}`))
}
