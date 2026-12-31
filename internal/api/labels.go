package api

import (
	"cmp"
	"html/template"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/qr"
	"github.com/tasantiago/patchd/internal/store"
)

// Etiqueta com QR (docs/etiquetas.md): colada no gabinete, a pessoa lê o nome do computador ao telefone
// e quem vai até a mesa aponta a câmera do celular e cai na página dele. O QR só tem o endereço da
// página: sem entrar no painel, ele não mostra nada.

// labelsPerPage: dez folhas A4 de 24 etiquetas (3 por 8).
const (
	labelsPerSheet = 24
	labelsPerPage  = 10 * labelsPerSheet
)

type labelItem struct {
	Name, Tombo, Local string
	Long               bool // o nome não cabe no tamanho grande
	QR                 template.HTML
}

type labelsView struct {
	pageBase
	Items         []labelItem
	TooLong       bool
	Found, Sheets int
	Shown         string
	Prev, Next    string
	Back          string
	NoAddress     bool // sem endereço anunciado: o QR leva ao usado agora
	Address       string
	Bench         bool // as das fichas de provisionamento
}

// panelAddress: o endereço do painel que vai no QR: o anunciado, ou o que a pessoa está usando.
func (a *api) panelAddress(r *http.Request) (address string, announced bool) {
	if a.publicURL != "" {
		return strings.TrimRight(a.publicURL, "/"), true
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return scheme + "://" + r.Host, false
}

// labelsPage: GET /painel/etiquetas?id=ID, ou com o filtro do Inventário (q, campo, predio...).
func (a *api) labelsPage(w http.ResponseWriter, r *http.Request) {
	params := r.URL.Query()
	q := parseEquipQuery(params)
	v := labelsView{pageBase: a.base(r, "Etiquetas", "inventario")}
	all, err := a.fleetEquip(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	var list []equip
	if id := params.Get("id"); id != "" {
		i := slices.IndexFunc(all, func(e equip) bool { return e.ID == id })
		if i < 0 {
			http.NotFound(w, r)
			return
		}
		list, v.Back = all[i:i+1], machinePath(id)
	} else {
		v.Sub = q.OS
		list = filterEquip(all, q)
		back := q
		back.Page = 1
		v.Back = back.href("/painel/inventario")
		// Na ordem de andar: prédio, sala e nome. Quem cola não volta à mesma sala.
		slices.SortStableFunc(list, func(x, y equip) int {
			return cmp.Or(compareText(x.localText(), y.localText()), compareText(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
		})
	}
	v.Found = len(list)
	pages := max(1, (len(list)+labelsPerPage-1)/labelsPerPage)
	q.Page = min(q.Page, pages)
	link := func(n int) string {
		vals := q.values()
		vals.Set("pagina", strconv.Itoa(n))
		return "/painel/etiquetas?" + vals.Encode()
	}
	if q.Page > 1 {
		v.Prev = link(q.Page - 1)
	}
	if q.Page < pages {
		v.Next = link(q.Page + 1)
	}
	from := (q.Page - 1) * labelsPerPage
	list = list[from:min(from+labelsPerPage, len(list))]
	if pages > 1 {
		v.Shown = strconv.Itoa(from+1) + "–" + strconv.Itoa(from+len(list)) + " de " + strconv.Itoa(v.Found)
	}
	v.Sheets = (len(list) + labelsPerSheet - 1) / labelsPerSheet
	address, announced := a.panelAddress(r)
	v.Address, v.NoAddress = address, !announced
	for _, e := range list {
		target := address + machinePath(e.ID)
		if len(target) > qr.MaxBytes {
			v.TooLong = true
			v.Items = nil
			break
		}
		item, err := label(target, cmp.Or(e.Name, short(e.ID)), e.Asset.Tombo, e.localText())
		if err != nil {
			a.internalError(w, r, "montar o QR da etiqueta", err)
			return
		}
		v.Items = append(v.Items, item)
	}
	a.render(w, r, http.StatusOK, "etiquetas", v)
}

// label monta uma etiqueta, com o QR do endereço.
func label(address, name, tombo, local string) (labelItem, error) {
	code, err := qr.Encode([]byte(address))
	if err != nil {
		return labelItem{}, err
	}
	// #nosec G203 -- o SVG é montado por internal/qr só com números; o título é fixo
	return labelItem{Name: name, Long: utf8.RuneCountInString(name) > 15, Tombo: tombo, Local: local, QR: template.HTML(code.SVG("QR da página do computador"))}, nil
}

// provisionLabelsPage: GET /painel/provisionamento/etiquetas: as dos computadores com ficha aberta, ou a de uma só (ficha=ID). O QR abre a ficha: na bancada,
// quem aponta o celular vê o que falta naquele computador.
func (a *api) provisionLabelsPage(w http.ResponseWriter, r *http.Request) {
	v := labelsView{pageBase: a.base(r, "Etiquetas", "provisionamento"), Back: provisionHref, Bench: true}
	f := store.ProvisionFilter{Open: true, Limit: 5000}
	if id := r.URL.Query().Get("ficha"); id != "" {
		n, _ := strconv.ParseInt(id, 10, 64)
		if n < 1 {
			http.NotFound(w, r)
			return
		}
		f, v.Back = store.ProvisionFilter{ID: n}, provisionPath(n)
	}
	list, err := a.store.ProvisionOrders(r.Context(), f)
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	if len(list) == 0 && f.ID != 0 {
		http.NotFound(w, r)
		return
	}
	address, announced := a.panelAddress(r)
	if v.Found = len(list); v.Found > labelsPerPage {
		list, v.Shown = list[:labelsPerPage], "as "+strconv.Itoa(labelsPerPage)+" mais novas"
	}
	v.Address, v.NoAddress, v.Sheets = address, !announced, (len(list)+labelsPerSheet-1)/labelsPerSheet
	for _, o := range list {
		target := address + provisionPath(o.ID)
		if len(target) > qr.MaxBytes {
			v.TooLong = true
			v.Items = nil
			break
		}
		item, err := label(target, o.Hostname, o.Tombo, provisionPlace(o))
		if err != nil {
			a.internalError(w, r, "montar o QR da etiqueta", err)
			return
		}
		v.Items = append(v.Items, item)
	}
	a.render(w, r, http.StatusOK, "etiquetas", v)
}

// compareText: ordem de texto com o vazio no fim, sem diferença de maiúsculas.
func compareText(x, y string) int {
	if c, ok := emptyLast(x == "", y == ""); ok {
		return c
	}
	return cmp.Compare(strings.ToLower(x), strings.ToLower(y))
}

// labelsHref: as etiquetas do que o Inventário está mostrando.
func (q equipQuery) labelsHref() string {
	return "/painel/etiquetas?" + q.values().Encode()
}

const labelsCSS = `
.etiquetas{display:grid;grid-template-columns:repeat(auto-fill,minmax(min(16rem,100%),1fr));gap:.6rem;list-style:none;margin:0;padding:0}
.etiqueta{display:flex;align-items:center;gap:.6rem;padding:.5rem;border:1px dashed var(--borda);border-radius:4px;background:#fff;break-inside:avoid;overflow:hidden}
.etiqueta svg.qr{flex:0 0 5.5rem;width:5.5rem;height:5.5rem}.etiqueta div{min-width:0;font-size:.75rem;line-height:1.3;overflow-wrap:anywhere}.etiqueta b{display:block;font-size:1.05rem;line-height:1.15}.etiqueta b.longo{font-size:.85rem}.etiqueta .onde{display:-webkit-box;-webkit-box-orient:vertical;-webkit-line-clamp:2;overflow:hidden}
@media print{@page{size:A4;margin:8mm}.lado,.barra-topo,body:has(.etiquetas) main>:not(.etiquetas){display:none!important}body:has(.etiquetas),body:has(.etiquetas) main{background:#fff;margin:0;padding:0;max-width:none}
.etiquetas{grid-template-columns:repeat(3,1fr);gap:0}.etiqueta{height:35mm;padding:2mm;border:1px dashed #bbb;border-radius:0;color:#000}.etiqueta svg.qr{flex-basis:26mm;width:26mm;height:26mm}.etiqueta div{font-size:8pt}.etiqueta b{font-size:12pt}.etiqueta b.longo{font-size:9pt}.etiqueta .muted{color:#333}}
`

func init() {
	template.Must(pages.New("etiquetas").Parse(`{{template "topo" .}}
<div><h1>Etiquetas</h1>
{{if .TooLong}}<p class="aviso atencao" role="alert"><strong>O endereço completo não cabe no QR Code.</strong> A página de etiquetas precisa de um endereço público mais curto. Confira <code>PATCHD_PUBLIC_URL</code> com a administração do servidor.</p><a class="btn" href="{{.Back}}">Voltar</a>{{else}}
<p class="muted">{{if .Bench}}Cole no gabinete, ainda na bancada: a câmera do celular abre a ficha do computador, com o que falta nele, e depois da entrega o nome continua servindo ao telefone.{{else}}Cole no gabinete ou no monitor: a pessoa lê o nome ao telefone, e a câmera do celular abre a página do computador no painel.{{end}} Para imprimir, use Ctrl+P (⌘P no Mac), papel A4, sem margens extras.</p>
{{if .NoAddress}}<p class="aviso atencao">O servidor não tem endereço HTTPS configurado (PATCHD_PUBLIC_URL). O QR leva a <code>{{.Address}}</code>, o endereço que você está usando agora: confira se o celular chega nele.</p>{{end}}
<div class="card"><div class="card-cab"><h2>{{.Found}} etiqueta(s){{if .Shown}} <span class="muted">({{.Shown}})</span>{{end}}</h2><span class="grupo-btn">{{if .Prev}}<a class="btn" href="{{.Prev}}">‹ anteriores</a>{{end}}{{if .Next}}<a class="btn" href="{{.Next}}">próximas ›</a>{{end}}<a class="btn" href="{{.Back}}">Voltar</a></span></div>
<p class="muted">{{if .Items}}{{.Sheets}} folha(s) A4 nesta página, 24 por folha, {{if .Bench}}da ficha mais nova para a mais antiga{{else}}na ordem de prédio e sala{{end}}.{{else}}Nenhum computador {{if .Bench}}com ficha aberta{{else}}com este filtro{{end}}.{{end}}</p></div>{{end}}</div>
{{if .Items}}<ul class="etiquetas">{{range .Items}}<li class="etiqueta">{{.QR}}<div><b{{if .Long}} class="longo"{{end}}>{{.Name}}</b>{{if .Tombo}}Tombo {{.Tombo}}<br>{{end}}{{if .Local}}<span class="muted onde">{{.Local}}</span>{{end}}<span class="muted">Precisou de ajuda? Diga este nome.</span></div></li>{{end}}</ul>{{end}}
{{template "fim" .}}`))
}
