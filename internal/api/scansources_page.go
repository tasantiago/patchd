package api

import (
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
)

type sourceMachineRow struct {
	Name, Href, ShortID string
	Alerts              []sourceAlert
}

type patchSourcesView struct {
	pageBase
	Aux                         bool
	AuxCount                    int
	Q, Clear, Shown, Prev, Next string
	Rows                        []sourceMachineRow
}

// A busca e a paginação operam sobre computadores, mantendo juntas as falhas
// de cada um mesmo quando só uma fonte corresponde ao filtro.
func (a *api) patchSourcesPage(w http.ResponseWriter, r *http.Request) {
	list, err := a.store.SourceFailures(r.Context(), "")
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "listar falhas na busca de atualizações", err)
		return
	}
	q := r.URL.Query()
	v := patchSourcesView{pageBase: a.base(r, "Patch", "patch"), Aux: q.Get("auxiliares") == "1", Clear: patchSourcesHref}
	v.Sub = "fontes"
	v.Badges.Sources = countSourceMachines(list)
	if v.Aux {
		v.Clear = auxSourcesHref
	}
	aux := make(map[string]bool)
	selected := list[:0]
	for _, f := range list {
		isAux := auxSource(f.Source)
		if isAux {
			aux[f.MachineID] = true
		}
		if isAux == v.Aux {
			selected = append(selected, f)
		}
	}
	v.AuxCount = len(aux)
	byID := make(map[string]int)
	for _, al := range a.sourceAlerts(selected, a.now()) {
		i, ok := byID[al.MachineID]
		if !ok {
			i = len(v.Rows)
			byID[al.MachineID] = i
			row := sourceMachineRow{Name: al.Name, Href: machinePath(al.MachineID)}
			if al.Name != al.MachineID {
				row.ShortID = short(al.MachineID)
			}
			v.Rows = append(v.Rows, row)
		}
		v.Rows[i].Alerts = append(v.Rows[i].Alerts, al)
	}
	v.Q, _ = fleetNeedle(q)
	base := v.Clear
	if v.Q != "" {
		needle := foldText(v.Q)
		v.Rows = slices.DeleteFunc(v.Rows, func(row sourceMachineRow) bool {
			for _, al := range row.Alerts {
				if strings.Contains(foldText(al.Name+" "+al.MachineID+" "+al.Source+" "+al.Text), needle) {
					return false
				}
			}
			return true
		})
		base += "&q=" + url.QueryEscape(v.Q)
	}
	if n := len(v.Rows); n > 0 {
		const per = 50
		page, pages := pageOf(q.Get("pagina"), n, per)
		start, end := (page-1)*per, min(page*per, n)
		v.Rows = v.Rows[start:end]
		v.Shown = fmt.Sprintf("%d–%d de %d", start+1, end, n)
		if page > 1 {
			v.Prev = fmt.Sprintf("%s&pagina=%d", base, page-1)
		}
		if page < pages {
			v.Next = fmt.Sprintf("%s&pagina=%d", base, page+1)
		}
	}
	a.render(w, r, http.StatusOK, "patch-fontes", v)
}

var _ = template.Must(pages.New("patch-fontes").Parse(`{{template "topo" .}}
<h1>Atualizações <span class="muted">› Falhas na busca</span></h1>
{{template "patch-abas" "fontes"}}
<ul class="kpis" aria-label="Computadores com falhas por tipo de fonte">
<li><a class="kpi{{if not .Aux}} ativo{{end}}" href="/painel/patch?aba=fontes"{{if not .Aux}} aria-current="true"{{end}}><span class="kpi-rot">Fontes principais</span><span class="kpi-val {{cor "v-vermelho" .Badges.Sources}}">{{.Badges.Sources}}</span><span class="kpi-sub">Computadores contados no menu Atualizações</span></a></li>
<li><a class="kpi{{if .Aux}} ativo{{end}}" href="/painel/patch?aba=fontes&amp;auxiliares=1"{{if .Aux}} aria-current="true"{{end}}><span class="kpi-rot">Fontes auxiliares</span><span class="kpi-val {{cor "v-laranja" .AuxCount}}">{{.AuxCount}}</span><span class="kpi-sub">Catálogo offline e Microsoft Update de reserva</span></a></li>
</ul>
<p class="muted">Cada computador conta uma vez por grupo e pode aparecer nos dois. Abra o computador para investigar a falha.</p>
<form class="busca" method="get" action="/painel/patch">
<input type="hidden" name="aba" value="fontes">{{if .Aux}}<input type="hidden" name="auxiliares" value="1">{{end}}
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Computador, fonte ou erro" aria-label="Pesquisar por computador, fonte ou erro">
<button type="submit">Buscar</button>{{if .Q}}<a href="{{.Clear}}">Limpar busca</a>{{end}}
</form>
<div class="card"><div class="card-cab"><h2>Falhas nas fontes {{if .Aux}}auxiliares{{else}}principais{{end}}</h2>{{if .Shown}}<span class="muted">Computadores · {{.Shown}}</span>{{end}}</div>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Última busca</th></tr></thead>
<tbody>{{range .Rows}}<tr><td><a href="{{.Href}}"><strong>{{.Name}}</strong></a>{{if .ShortID}}<div class="muted">ID {{.ShortID}}</div>{{end}}</td>
<td><ul class="seg-itens">{{range .Alerts}}<li><strong>{{.Label}}</strong> · {{.Error}}<div class="muted">{{.Scanned}} · {{if .LastOK}}{{.LastOK}}{{else}}sem resposta anterior registrada{{end}}</div></li>{{end}}</ul></td></tr>{{end}}</tbody></table></div>
{{if or .Prev .Next}}<nav class="paginas" aria-label="Páginas de falhas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>{{end}}
{{else}}<p class="vazio">{{if .Q}}Nenhum computador corresponde à busca neste grupo.{{else}}Nenhum computador com falha neste grupo.{{end}}</p>{{end}}
</div>
{{template "fim"}}`))
