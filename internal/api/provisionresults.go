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
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os resultados do provisionamento (docs/provisionamento.md): que imagem deu certo em que modelo, e quantas das que terminaram deram certo. Sai das fichas e da
// história delas; nada é anotado à parte.

const resultsHref = provisionHref + "/resultados"

type tried struct {
	Image int64
	Model string // vazio: não se sabe
}

// resultRow é uma imagem num modelo.
type resultRow struct {
	tried
	ImageName string
	Revision  int       // a mais nova que foi entregue nele
	Latest    int       // a de agora
	Last      time.Time // a última entrega
	When      string    // e o dia dela, para a tela
	provision.Tally
}

type resultOrder struct {
	provision.Order
	provision.Attempt
	Model string
}

// resultOrders: as fichas, com o modelo do computador e o que houve na instalação. all: o parque, se já foi lido.
func (a *api) resultOrders(ctx context.Context, all []equip) ([]resultOrder, error) {
	orders, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 20000})
	if err != nil {
		return nil, err
	}
	attempts, err := a.store.ProvisionAttempts(ctx)
	if err != nil {
		return nil, err
	}
	models := make(map[string]string, len(all))
	for _, e := range all {
		models[e.ID] = texto.Model(e.Manufacturer, e.Model)
	}
	out := make([]resultOrder, 0, len(orders))
	for _, o := range orders {
		model := ""
		if o.Delivery != nil {
			model = o.Delivery.Model
		}
		out = append(out, resultOrder{o, attempts[o.ID], cmp.Or(model, models[o.NewMachineID], models[o.MachineID])})
	}
	return out, nil
}

// byModel soma por imagem e modelo, dos mais usados para os menos.
func byModel(l []resultOrder) []resultRow {
	at := map[tried]int{}
	var out []resultRow
	for _, o := range l {
		k := tried{o.ImageID, o.Model}
		n, ok := at[k]
		if !ok {
			n = len(out)
			at[k] = n
			out = append(out, resultRow{tried: k, ImageName: o.ImageName, Latest: o.ImageLatest})
		}
		r := &out[n]
		r.Add(o.Order, o.Attempt)
		if o.State == provision.Delivered {
			r.Revision = max(r.Revision, o.ImageRevision)
			if o.ClosedAt != nil && o.ClosedAt.After(r.Last) {
				r.Last, r.ImageName = *o.ClosedAt, o.ImageName
			}
		}
	}
	slices.SortStableFunc(out, func(x, y resultRow) int {
		return cmp.Or(cmp.Compare(boolInt(x.Model == ""), boolInt(y.Model == "")), cmp.Compare(y.Success+y.Failure, x.Success+x.Failure), strings.Compare(x.Model, y.Model), strings.Compare(x.ImageName, y.ImageName))
	})
	return out
}

// triedSoFar: para as conferências da autorização, o que já houve com cada imagem em cada modelo.
func (a *api) triedSoFar(ctx context.Context, all []equip) (map[tried]provision.Tally, error) {
	l, err := a.resultOrders(ctx, all)
	if err != nil {
		return nil, err
	}
	out := map[tried]provision.Tally{}
	for _, r := range byModel(l) {
		out[r.tried] = r.Tally
	}
	return out, nil
}

// checkModel: a imagem que nunca foi entregue neste modelo pode não ter o driver dele.
func checkModel(i provision.Image, model string, t provision.Tally) (level, text string) {
	switch {
	case model == "" || t.Success > 0:
		return "", ""
	case t.Failure+t.Stops > 0:
		return checkWarn, fmt.Sprintf("Esta imagem já falhou neste modelo (%s), e nunca foi entregue nele. Veja o que o instalador escreveu antes de tentar de novo.", model)
	case i.Proven > 0:
		return checkOK, fmt.Sprintf("Esta imagem já foi entregue em outros modelos, e ainda não neste (%s). Pode faltar um driver: vá até a entrega com ele antes de fazer os outros iguais.", model)
	}
	return "", ""
}

type resultsQuery struct {
	Days  int
	Place string
}

func parseResults(q url.Values) resultsQuery {
	h := parseHistory(q)
	return resultsQuery{h.Days, texto.Clip(provision.Line(q.Get("predio")), 120)}
}

func (h resultsQuery) values() string {
	v := url.Values{}
	if h.Days > 0 {
		v.Set("dias", strconv.Itoa(h.Days))
	}
	if h.Place != "" {
		v.Set("predio", h.Place)
	}
	if len(v) == 0 {
		return ""
	}
	return "?" + v.Encode()
}

// filter: as que terminaram no período, e as de agora, que ainda não terminaram.
func (h resultsQuery) filter(l []resultOrder, now time.Time) []resultOrder {
	return slices.DeleteFunc(l, func(o resultOrder) bool {
		return h.Place != "" && !strings.EqualFold(o.Building, h.Place) || h.Days > 0 && o.ClosedAt != nil && now.Sub(*o.ClosedAt) > time.Duration(h.Days)*24*time.Hour
	})
}

type resultsView struct {
	pageBase
	H      resultsQuery
	Days   any
	Places []string
	Sum    provision.Tally
	Rate   int
	HasSum bool
	Rows   []resultRow
	CSV    string
}

// Good: as que já deram certo e nunca falharam. Bad: só falhou.
func (r resultRow) Good() bool { return r.Success > 0 && r.Failure == 0 }
func (r resultRow) Bad() bool  { return r.Success == 0 && r.Failure+r.Stops > 0 }
func (r resultRow) Old() bool  { return r.Revision > 0 && r.Revision < r.Latest }
func (a *api) results(ctx context.Context, h resultsQuery) (rows []resultRow, sum provision.Tally, places []string, err error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, sum, nil, err
	}
	l, err := a.resultOrders(ctx, all)
	if err != nil {
		return nil, sum, nil, err
	}
	for _, o := range l {
		if o.Building != "" && !slices.Contains(places, o.Building) {
			places = append(places, o.Building)
		}
	}
	slices.Sort(places)
	l = h.filter(l, a.now())
	for _, o := range l {
		sum.Add(o.Order, o.Attempt)
	}
	rows = byModel(l)
	for i := range rows {
		if !rows[i].Last.IsZero() {
			rows[i].When, _, _ = strings.Cut(a.stamp(rows[i].Last), " ")
		}
	}
	return rows, sum, places, nil
}

// provisionResultsPage: GET /painel/provisionamento/resultados (dias, predio).
func (a *api) provisionResultsPage(w http.ResponseWriter, r *http.Request) {
	v := resultsView{pageBase: a.base(r, "Resultados por modelo", "provisionamento"), H: parseResults(r.URL.Query()), Days: historyDays}
	var err error
	if v.Rows, v.Sum, v.Places, err = a.results(r.Context(), v.H); err != nil {
		a.internalError(w, r, "somar os resultados do provisionamento", err)
		return
	}
	v.Rate, v.HasSum = v.Sum.Rate()
	v.CSV = resultsHref + ".csv" + v.H.values()
	a.render(w, r, http.StatusOK, "provisionamento-resultados", v)
}

// provisionResultsCSV: GET /painel/provisionamento/resultados.csv, com o mesmo filtro.
func (a *api) provisionResultsCSV(w http.ResponseWriter, r *http.Request) {
	rows, _, _, err := a.results(r.Context(), parseResults(r.URL.Query()))
	if err != nil {
		a.internalError(w, r, "somar os resultados do provisionamento", err)
		return
	}
	header := []string{"modelo", "imagem", "entregues", "falhas", "paradas_com_erro", "canceladas", "em_andamento", "sucesso_por_cento", "revisao_entregue", "revisao_de_agora", "ultima_entrega_utc"}
	data := make([][]string, 0, len(rows))
	for _, x := range rows {
		rate, last, rev := "", "", ""
		if p, ok := x.Rate(); ok {
			rate = strconv.Itoa(p)
		}
		if !x.Last.IsZero() {
			last = export.When(x.Last)
		}
		if x.Revision > 0 {
			rev = strconv.Itoa(x.Revision)
		}
		data = append(data, []string{x.Model, x.ImageName, strconv.Itoa(x.Success), strconv.Itoa(x.Failure), strconv.Itoa(x.Stops), strconv.Itoa(x.Canceled), strconv.Itoa(x.Pending), rate, rev, strconv.Itoa(x.Latest), last})
	}
	a.sendCSV(w, r, "patchd-resultados-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

func init() {
	template.Must(pages.New("provisionamento-resultados").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "historico")}}
<header class="pv-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Que imagem já foi entregue em que modelo, e quantas instalações deram certo. Sai das fichas: não há o que preencher.</p></div></header>
<form class="busca" method="get" action="/painel/provisionamento/resultados"><label class="sr" for="re-dias">Quando</label><select id="re-dias" name="dias">{{$d := .H.Days}}{{range .Days}}<option value="{{.Days}}"{{if eq .Days $d}} selected{{end}}>{{.Label}}</option>{{end}}</select>
{{if .Places}}<label class="sr" for="re-predio">Prédio</label><select id="re-predio" name="predio"><option value="">Todos os prédios</option>{{$p := .H.Place}}{{range .Places}}<option value="{{.}}"{{if eq . $p}} selected{{end}}>{{localNome .}}</option>{{end}}</select>{{end}}<button type="submit">Mostrar</button></form>
<section class="card"><h2>{{if .HasSum}}{{.Rate}}% deram certo{{else}}Nenhuma instalação terminou ainda{{end}}</h2>
<p>{{if .HasSum}}{{.Sum.Success}} {{if eq .Sum.Success 1}}entregue{{else}}entregues{{end}} e {{.Sum.Failure}} {{if eq .Sum.Failure 1}}que falhou{{else}}que falharam{{end}}. {{end}}Fora da conta: {{.Sum.Canceled}} {{if eq .Sum.Canceled 1}}cancelada{{else}}canceladas{{end}} e {{.Sum.Pending}} em andamento.{{if .Sum.Stops}} O instalador parou com erro {{.Sum.Stops}} {{if eq .Sum.Stops 1}}vez{{else}}vezes{{end}}, contando as que deram certo depois.{{end}}</p>
<p class="muted">Falha é a ficha cancelada depois de a instalação começar, sem o computador ter voltado. O instalador do Windows não avisa que começou: cancelada, a dele conta como cancelada.</p></section>
<div class="card"><div class="card-cab"><h2>Por modelo</h2>{{if .Rows}}<a class="btn sec" href="{{.CSV}}">Baixar planilha</a>{{end}}</div>
{{if .Rows}}<ul class="pv-lista lt-lista">{{range .Rows}}<li class="pv-item">{{if .Good}}<span class="pv-nivel nivel-pill ok">deu certo</span>{{else if .Bad}}<span class="pv-nivel nivel-pill grave">só falhou</span>{{else if .Success}}<span class="pv-nivel nivel-pill atencao">nem sempre</span>{{else}}<span class="pv-nivel nivel-pill">sem prova</span>{{end}}
<div class="pv-quem"><span>{{or .Model "Modelo não conhecido"}}</span></div><div class="hi-que"><span>{{.ImageName}}</span>{{if .Revision}}<small class="muted">entregue com a revisão {{.Revision}}{{if .Old}}; a de agora é a {{.Latest}}{{end}}</small>{{end}}</div>
<div class="pv-para"><span>{{.Success}} {{if eq .Success 1}}entregue{{else}}entregues{{end}}{{if .Failure}} · {{.Failure}} {{if eq .Failure 1}}falhou{{else}}falharam{{end}}{{end}}</span>{{if .When}}<small class="muted">a última em {{.When}}</small>{{end}}{{if .Stops}}<small class="muted">parou com erro {{.Stops}} {{if eq .Stops 1}}vez{{else}}vezes{{end}}</small>{{end}}{{if .Pending}}<small class="muted">{{.Pending}} em andamento</small>{{end}}{{if .Canceled}}<small class="muted">{{.Canceled}} {{if eq .Canceled 1}}cancelada{{else}}canceladas{{end}}</small>{{end}}</div></li>{{end}}</ul>
{{else}}<p class="vazio"><strong>Nenhuma ficha neste período</strong></p>{{end}}</div>
</div>{{template "fim"}}`))
}
