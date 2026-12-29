package api

import (
	"cmp"
	"fmt"
	"html/template"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/ui"
	"github.com/tasantiago/patchd/internal/winmedia"
)

// A aparência do Provisionamento (docs/provisionamento.md): as abas, o caminho de cada computador e o próximo passo dele. Uma tela só diz o que se pode fazer
// agora; o resto fica recolhido.

var (
	icAutoriza = ui.Icon(`<path d="M12 3l8 3v6c0 4.5-3.4 8.3-8 9-4.6-.7-8-4.5-8-9V6l8-3z"/><path d="M8.5 12l2.4 2.4 4.6-4.8"/>`)
	icPenDrive = ui.Icon(`<rect x="7" y="8" width="10" height="13" rx="2"/><path d="M9 8V3h6v5M11 5.5v.01M13 5.5v.01"/>`)
	icInstala  = ui.Icon(`<rect x="3" y="4" width="18" height="12" rx="2"/><path d="M12 7v5.5M9.6 10.3L12 12.7l2.4-2.4M8 20h8"/>`)
	icEntrega  = ui.Icon(`<path d="M9 11.5l2.2 2.2L20.5 4.5"/><path d="M20 12v6a2 2 0 0 1-2 2H6a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2h9"/>`)
	icRelogio  = ui.Icon(`<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.2 2"/>`)
	icRoteiro  = ui.Icon(`<path d="M10 6h11M10 12h11M10 18h11"/><path d="M3 6l1.5 1.5L7 5M3 12l1.5 1.5L7 11M3 18l1.5 1.5L7 17"/>`)
	icDisco    = ui.Icon(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.5"/>`)
	icColunas  = ui.Icon(`<rect x="3" y="4" width="5" height="16" rx="1.5"/><rect x="9.5" y="4" width="5" height="11" rx="1.5"/><rect x="16" y="4" width="5" height="7" rx="1.5"/>`)
	icJanelas  = ui.Icon(`<rect x="3.5" y="3.5" width="17" height="17" rx="2"/><path d="M3.5 12h17M12 3.5v17"/>`)
	icCerto    = ui.Icon(`<circle cx="12" cy="12" r="9"/><path d="M8.2 12.3l2.6 2.6 5-5.4"/>`)
	icOlhe     = ui.Icon(`<path d="M12 4l9 16H3z"/><path d="M12 10v4.5M12 17.4v.01"/>`)
	icPare     = ui.Icon(`<circle cx="12" cy="12" r="9"/><path d="M9 9l6 6M15 9l-6 6"/>`)
	icTerminal = ui.Icon(`<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M7 9l3 3-3 3M12.5 15H17"/>`)
)

// moduleTab: uma aba do módulo.
type moduleTab struct {
	Href, Label string
	Icon        template.HTML
	On          bool
}

func provisionTabs(on string) []moduleTab {
	l := []moduleTab{{provisionHref, "Computadores", template.HTML(icInstala), on == "inicio"}, {benchHref, "Bancada", template.HTML(icColunas), on == "bancada"},
		{winmedia.BootPanelPath, "ISO", template.HTML(icPenDrive), on == "iso"},
		{provisionHref + "/historico", "Histórico", template.HTML(icRelogio), on == "historico"}, {imagesHref, "Imagens", template.HTML(icDisco), on == "imagens"},
		{provisionHref + "/roteiro", "Roteiro da casa", template.HTML(icRoteiro), on == "roteiro"}} // #nosec G203 -- os desenhos são constantes daqui
	return l
}

// As etapas em andamento, na ordem do caminho: é a coluna da bancada (benchCard) e o filtro da página inicial.
var stageIDs = []string{"autorizar", "formatar", "instalando", "entregar"}

type tileAction struct{ Href, Label string }

type stageTile struct {
	ID, Label, Hint string
	Icon            template.HTML
	N, Alerts       int
	On              bool
	Act             *tileAction
}

// stageTiles: quantos computadores há em cada etapa. chosen: a que a pessoa escolheu ver.
func stageTiles(cards []orderCard, chosen string, support, authorize bool) []stageTile {
	l := []stageTile{
		{ID: stageIDs[0], Label: "Falta autorizar", Hint: "Aguardando revisão", Icon: template.HTML(icAutoriza)},
		{ID: stageIDs[1], Label: "Pode formatar", Hint: "Liberados para instalação", Icon: template.HTML(icPenDrive)},
		{ID: stageIDs[2], Label: "Instalando", Hint: "Em instalação pelo pen drive", Icon: template.HTML(icInstala)},
		{ID: stageIDs[3], Label: "Conferir e entregar", Hint: "Agente conectado", Icon: template.HTML(icEntrega)}} // #nosec G203 -- os desenhos são constantes daqui
	ready := 0
	for _, c := range cards {
		l[c.Lane].N++
		if c.Alert != "" {
			l[c.Lane].Alerts++
		}
		if c.Lane == 0 && c.Editable {
			ready++
		}
	}
	for i := range l {
		l[i].On = chosen == l[i].ID
	}
	if authorize && ready > 1 {
		l[0].Act = &tileAction{provisionHref + "/autorizar", "Autorizar vários"}
	}
	if support && l[1].N > 1 {
		l[1].Act = &tileAction{provisionHref + "/pendrive", "Um pen drive para vários"}
	}
	return l
}

// pathStep: um ponto do caminho de um computador. Class: "feito", "agora", "parou" ou vazio (ainda não chegou lá).
type pathStep struct {
	Label, Class string
	When, Who    string
}

// orderPath: o caminho inteiro da ficha, com quem fez e quando.
func (a *api) orderPath(o provision.Order) []pathStep {
	at := func(t *time.Time) string {
		if t == nil {
			return ""
		}
		return a.stamp(*t)
	}
	l := []pathStep{{Label: "Ficha", When: a.stamp(o.CreatedAt), Who: o.CreatedBy}, {Label: "Autorização"}, {Label: "Instalação"}, {Label: "Volta"}, {Label: "Entrega"}}
	done := map[string]int{provision.Prepared: 1, provision.Authorized: 2, provision.Installing: 2, provision.Installed: 4, provision.Delivered: 5}[o.State]
	if o.State == provision.Canceled {
		done = 1
		if o.InstalledAt != nil {
			done = 4
		} else if o.AuthorizedAt != nil {
			done = 2
		}
	}
	expired := o.Expired(a.now())
	if expired {
		done = 1
	}
	if o.AuthorizedAt != nil {
		l[1].When, l[1].Who = at(o.AuthorizedAt), o.AuthorizedBy
	}
	if o.StageAt != nil && o.State != provision.Installed && o.State != provision.Delivered {
		l[2].When = at(o.StageAt)
	}
	l[3].When = at(o.InstalledAt)
	if o.State == provision.Delivered {
		l[4].When, l[4].Who = at(o.ClosedAt), o.ClosedBy
	}
	for i := range l {
		switch {
		case i < done:
			l[i].Class = "feito"
		case i == done && o.State == provision.Canceled:
			l[i].Label, l[i].Class, l[i].When, l[i].Who = "Cancelada", "parou", at(o.ClosedAt), o.ClosedBy
		case i == done:
			l[i].Class = "agora"
			if expired || provision.Troubled(o.Stage) || a.provisionQuiet(o) {
				l[i].Class = "parou"
			}
		}
	}
	if o.State == provision.Installed || o.State == provision.Delivered { // nem toda volta passou por uma instalação que contou onde estava
		l[2].When, l[2].Who = "", ""
	}
	return l
}

// orderCard: um computador em andamento, com o caminho dele e o botão do próximo passo.
type orderCard struct {
	provision.Order
	benchCard
	Lane     int
	Path     []pathStep
	State    string // onde está, em palavras
	Class    string
	Act      string // o botão; vazio: não há o que esta pessoa possa fazer agora
	ActHref  string
	Editable bool
	Linux    bool
}

// support: a pessoa atende; authorize: ela pode autorizar a formatação.
func (a *api) orderCard(o provision.Order, book provision.Playbook, support, authorize bool) orderCard {
	now := a.now()
	lane, b := a.benchCard(o, book, now)
	c := orderCard{Order: o, benchCard: b, Lane: max(lane, 0), Path: a.orderPath(o), State: provision.StateLabel(o.State), Class: provisionClass(o.State), Editable: o.Editable(now), Linux: o.ImageOS == provision.Linux}
	r := a.provisionRow(o)
	c.State, c.Class = r.StateText, r.Class
	c.ActHref = c.Href
	switch {
	case c.Alert != "" && (c.Lane == 1 || c.Lane == 2) && !c.Editable:
		c.Act = "Ver o que houve"
	case c.Editable && authorize:
		c.Act, c.ActHref = "Conferir e autorizar", c.Href+"#autorizar"
	case c.Lane == 1 && support:
		c.Act, c.ActHref = "Baixar o pen drive", c.Href+"#pendrive"
	case c.Lane == 3 && support:
		c.Act, c.ActHref = "Conferir e entregar", reportPath(o.ID)
	}
	return c
}

// sortCards: o que pede atenção primeiro; depois, quem está mais perto do fim, e há mais tempo parado.
func sortCards(l []orderCard) {
	slices.SortStableFunc(l, func(x, y orderCard) int {
		if (x.Alert != "") != (y.Alert != "") {
			if x.Alert != "" {
				return -1
			}
			return 1
		}
		return cmp.Or(cmp.Compare(y.Lane, x.Lane), x.at.Compare(y.at))
	})
}

// Where: a sala e o prédio, sem o setor.
func (c orderCard) Where() string {
	o := c.Order
	o.Unit = ""
	return provisionPlace(o)
}

// PathText: o caminho em palavras, para quem ouve a tela.
func (c orderCard) PathText() string {
	n := 0
	for _, s := range c.Path {
		if s.Class == "feito" {
			n++
		}
	}
	return fmt.Sprintf("%d de %d etapas feitas", n, len(c.Path))
}

func init() {
	template.Must(pages.New("pv-desenho").Parse(`<svg class="pv-art" viewBox="0 0 300 172" fill="none" aria-hidden="true">
<defs>
<linearGradient id="pv-screen" x2="1" y2="1"><stop stop-color="#3784ea"/><stop offset="1" stop-color="#154486"/></linearGradient>
<linearGradient id="pv-edge" x2=".75" y2="1"><stop stop-color="#e5f4ff"/><stop offset="1" stop-color="#8dbdfd"/></linearGradient>
<pattern id="pv-dots" width="14" height="14" patternUnits="userSpaceOnUse"><circle cx="2" cy="2" r="1" fill="#a1cafb"/></pattern>
</defs>
<path fill="url(#pv-dots)" opacity=".28" d="M0 15h300v140H0z"/>
<ellipse fill="#092b61" opacity=".38" cx="152" cy="152" rx="117" ry="7"/>
<g stroke="#94c6ff" stroke-width="1.5" stroke-linejoin="round">
<rect x="196" y="41" width="55" height="109" rx="8" fill="#183b72"/>
<rect x="210" y="41" width="41" height="109" rx="8" fill="#205eba"/>
<path d="M219 55h23m-23 6h23m-23 6h23" opacity=".65"/>
<circle cx="231" cy="134" r="4" fill="#6ce3d5"/>
<path d="M112 117h31l5 29h-41z" fill="#689edd"/>
<rect x="84" y="145" width="86" height="6" rx="3" fill="url(#pv-edge)"/>
<rect x="41" y="21" width="172" height="105" rx="8" fill="#102d5d"/>
<rect x="47" y="27" width="160" height="88" rx="4" fill="url(#pv-screen)" stroke="none"/>
</g>
<g stroke="#f2f9ff" stroke-linecap="round" stroke-linejoin="round">
<circle cx="127" cy="61" r="19" stroke-opacity=".35" fill="#153f80" fill-opacity=".28"/>
<path d="M127 50v20m-8-8 8 8 8-8" stroke-width="3"/>
<path d="M82 94h90" stroke-width="5" opacity=".32"/><path d="M82 94h65" stroke-width="5"/>
<path d="M123 120h8" stroke-width="2"/>
<circle cx="204" cy="109" r="22" fill="#16baa5" stroke-width="3"/><path d="M194 109l7 7 13-14" stroke-width="4"/>
<path d="M20 67h9m-4.5-4.5v9M226 17h8m-4-4v8m36 71h11m-5.5-5.5v11" opacity=".75" stroke-width="2"/>
</g></svg>`))

	template.Must(pages.New("pv-abas").Parse(`{{define "pv-abas"}}<nav class="abas pv-abas" aria-label="Provisionamento">{{range .}}<a href="{{.Href}}"{{if .On}} class="ativa" aria-current="page"{{end}}>{{.Icon}}{{.Label}}</a>{{end}}</nav>{{end}}
{{define "pv-nivel"}}<span class="pv-nivel">{{if eq . "ok"}}` + icCerto + `{{else if eq . "grave"}}` + icPare + `{{else}}` + icOlhe + `{{end}}</span>{{end}}
{{define "pv-trilha"}}<ol class="pv-trilha" aria-label="O caminho deste computador">{{range .}}<li{{with .Class}} class="{{.}}"{{end}}{{if eq .Class "agora"}} aria-current="step"{{end}}><span class="pv-bola" aria-hidden="true">{{if eq .Class "feito"}}<svg class="ic" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="3" stroke-linecap="round" stroke-linejoin="round"><path d="M5.5 12.5l4 4 9-9.5"/></svg>{{else if eq .Class "parou"}}!{{end}}</span><b>{{.Label}}</b>{{if .When}}<small>{{.When}}</small>{{end}}{{if .Who}}<small>{{.Who}}</small>{{end}}<span class="sr">{{if eq .Class "feito"}}feita{{else if eq .Class "agora"}}é aqui que está{{else if eq .Class "parou"}}parou aqui{{else}}ainda não{{end}}</span></li>{{end}}</ol>{{end}}
{{define "pv-sistema"}}<span class="pv-so{{if .}} linux{{end}}" title="{{if .}}Linux{{else}}Windows{{end}}">{{if .}}` + icTerminal + `{{else}}` + icJanelas + `{{end}}</span>{{end}}
{{define "pv-linha"}}<li class="pv-item{{if .Alert}} pv-atencao{{end}}">{{template "pv-sistema" .Linux}}
<div class="pv-quem"><a href="{{.Href}}">{{.Name}}</a><small class="muted">{{if .Order.Tombo}}tombo {{.Order.Tombo}}{{else}}série {{.Serial}}{{end}} · {{.ImageName}}</small></div>
<div class="pv-onde"><span class="pv-mini" role="img" aria-label="{{.PathText}}">{{range .Path}}<i{{with .Class}} class="{{.}}"{{end}}></i>{{end}}</span><span><b>{{if .Alert}}{{.Alert}}{{else}}{{.State}}{{end}}</b> <small class="muted">{{.Since}}{{if .Note}} · {{.Note}}{{end}}</small></span></div>
<div class="pv-para">{{if .Unit}}<span>{{.Unit}}</span>{{else if not .Where}}<span class="muted">sem destino na ficha</span>{{end}}{{with .Where}}<small class="muted">{{.}}</small>{{end}}{{with .Order.Person}}<small class="muted">{{.}}</small>{{end}}</div>
<div class="pv-fazer">{{if .Act}}<a class="btn" href="{{.ActHref}}">{{.Act}}</a>{{else}}<a class="btn sec" href="{{.Href}}">Abrir a ficha</a>{{end}}</div></li>{{end}}`))
}
