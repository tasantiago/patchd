package api

import (
	"fmt"
	"html/template"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// A bancada (docs/provisionamento.md): todos os computadores em andamento numa tela só, cada um na coluna do ponto em que está, com o que precisa de alguém
// em destaque. Recarrega sozinha: serve para a tela da oficina.

const (
	benchHref    = provisionHref + "/bancada"
	benchRefresh = 60 // segundos
	benchColumn  = 60 // cartões por coluna
	// benchWait: parado na mesma coluna há mais que isso, pede atenção: esperando a autorização, ou esperando a entrega.
	benchWait = 3 * 24 * time.Hour
	// pacePeriod: os tempos são dos entregues neste período.
	pacePeriod = 90 * 24 * time.Hour
)

type benchCard struct {
	Href, Name, Tombo, Image, Place, Person string
	Since                                   string // há quanto tempo está assim
	Alert                                   string // por que alguém precisa olhar
	Note                                    string
	at                                      time.Time
}

type benchLane struct {
	Title, Hint string
	Cards       []benchCard
	More        int
	Total       int
	Alerts      int
}

type benchPace struct{ Label, Value, Hint string }

type benchView struct {
	pageBase
	AsOf   string
	Paused bool
	TV     bool
	Alerts int
	Lanes  []benchLane
	Pace   []benchPace
	Sample int // quantos entregues entraram na conta
}

// spanText: uma duração como se diz: "40 min", "5 h", "3 dias".
func spanText(d time.Duration) string {
	switch {
	case d <= 0:
		return "—"
	case d < time.Hour:
		return fmt.Sprintf("%d min", max(int(d.Minutes()), 1))
	case d < 10*time.Hour:
		if m := int(d.Minutes()) % 60; m >= 5 {
			return fmt.Sprintf("%d h %d min", int(d.Hours()), m)
		}
		return fmt.Sprintf("%d h", int(d.Hours()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h", int(d.Hours()))
	}
	return fmt.Sprintf("%d dias", int(d.Hours()/24))
}

// benchCard: a ficha no quadro, na coluna em que ela está (lane menor que zero: em nenhuma).
func (a *api) benchCard(o provision.Order, b provision.Playbook, today time.Time) (lane int, c benchCard) {
	now := a.now()
	c = benchCard{Href: provisionPath(o.ID), Name: o.Hostname, Tombo: o.Tombo, Image: o.ImageName, Place: provisionPlace(o), Person: o.Person, at: o.CreatedAt}
	mark := func(t *time.Time) {
		if t != nil {
			c.at = *t
		}
	}
	switch {
	case o.State == provision.Canceled:
		return -1, c
	case o.State == provision.Delivered:
		if o.ClosedAt == nil || o.ClosedAt.Before(today) {
			return -1, c
		}
		mark(o.ClosedAt)
		lane = 4
		if o.Delivery != nil {
			c.Note = "a " + o.Delivery.To
		}
	case o.State == provision.Installed:
		mark(o.InstalledAt)
		lane = 3
		if left := o.Missing(provision.StepsFor(b.After, o.ImageOS)); len(left) > 0 {
			c.Note = countOf(len(left), "falta um passo do roteiro", "faltam %d passos do roteiro")
		}
		if now.Sub(c.at) > benchWait {
			c.Alert = "esperando a entrega"
		}
	case o.State == provision.Installing:
		mark(o.StageAt)
		lane = 2
		c.Note = provision.StageLabel(o.Stage)
		if a.provisionQuiet(o) {
			c.Alert, c.Note = "sem sinal: veja se parou numa pergunta", ""
		}
	case o.Expired(now):
		mark(o.ExpiresAt)
		c.Alert = "a autorização venceu"
	case o.State == provision.Authorized:
		mark(o.AuthorizedAt)
		lane = 1
		if o.ExpiresAt != nil {
			c.Note = "até " + a.stamp(*o.ExpiresAt)
		}
	default:
		if now.Sub(c.at) > benchWait {
			c.Alert = "esperando a autorização"
		}
	}
	if (o.State == provision.Authorized || o.State == provision.Installing) && (o.Stage == provision.StageWrong || o.Stage == provision.StageHalted) {
		mark(o.StageAt)
		c.Alert, c.Note = map[string]string{provision.StageWrong: "o pen drive foi ligado em outro computador", provision.StageHalted: "o pen drive parou: há mais de um disco, ou nenhum"}[o.Stage], ""
	}
	c.Since = ago(now.Sub(c.at))
	return lane, c
}

// provisionBenchPage: GET /painel/provisionamento/bancada (pausa=1, tv=1).
func (a *api) provisionBenchPage(w http.ResponseWriter, r *http.Request) {
	ctx, now, q := r.Context(), a.now(), r.URL.Query()
	v := benchView{pageBase: a.base(r, "Bancada", "provisionamento"), AsOf: a.stamp(now), Paused: q.Get("pausa") == "1", TV: q.Get("tv") == "1"}
	if !v.Paused {
		v.Refresh = benchRefresh
	}
	orders, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Open: true, Limit: 5000})
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	recent, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Since: now.Add(-pacePeriod), Limit: 5000})
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	book, err := a.store.ProvisionPlaybook(ctx)
	if err != nil {
		a.internalError(w, r, "ler o roteiro", err)
		return
	}
	for _, o := range recent {
		if o.ClosedAt != nil {
			orders = append(orders, o)
		}
	}
	v.Lanes = []benchLane{{Title: "Falta autorizar", Hint: "A ficha está pronta."}, {Title: "Pode formatar", Hint: "Autorizados, esperando o técnico."}, {Title: "Instalando", Hint: "Pelo que o pen drive conta."},
		{Title: "Conferir e entregar", Hint: "Voltaram com o agente."}, {Title: "Entregues hoje", Hint: "Desde a meia-noite."}}
	today := a.startOfDay(now)
	for _, o := range orders {
		i, c := a.benchCard(o, book, today)
		if i < 0 {
			continue
		}
		l := &v.Lanes[i]
		if l.Total++; c.Alert != "" {
			l.Alerts++
			v.Alerts++
		}
		l.Cards = append(l.Cards, c)
	}
	for i := range v.Lanes {
		l := &v.Lanes[i]
		// O que pede atenção primeiro, e o que espera há mais tempo; nos entregues, o último primeiro.
		slices.SortStableFunc(l.Cards, func(x, y benchCard) int {
			if (x.Alert != "") != (y.Alert != "") {
				if x.Alert != "" {
					return -1
				}
				return 1
			}
			if i == len(v.Lanes)-1 {
				return y.at.Compare(x.at)
			}
			return x.at.Compare(y.at)
		})
		if len(l.Cards) > benchColumn {
			l.More, l.Cards = len(l.Cards)-benchColumn, l.Cards[:benchColumn]
		}
	}
	if p := provision.PaceOf(orders, now.Add(-pacePeriod)); p.Delivered > 0 {
		v.Sample = p.Delivered
		v.Pace = []benchPace{{"Até autorizar", spanText(p.Approve), "da ficha aberta à autorização"}, {"Até voltar", spanText(p.Install), "da autorização ao agente falar"},
			{"Até entregar", spanText(p.Deliver), "da volta à entrega"}, {"Tudo", spanText(p.Total), "da ficha à entrega"}}
	}
	name := "provisionamento-bancada"
	if v.TV {
		name += "-tv"
	}
	a.render(w, r, http.StatusOK, name, v)
}

// startOfDay: a meia-noite de hoje, no fuso do painel.
func (a *api) startOfDay(now time.Time) time.Time {
	loc, err := time.LoadLocation(a.tz())
	if err != nil {
		loc = time.UTC
	}
	t := now.In(loc)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
}

// benchLine: a bancada numa frase, para o robô: o que pede alguém agora.
func (a *api) benchLine(orders []provision.Order, b provision.Playbook) string {
	names := map[string][]string{}
	var kinds []string
	for _, o := range orders {
		if _, c := a.benchCard(o, b, a.now()); c.Alert != "" && o.ClosedAt == nil {
			if len(names[c.Alert]) == 0 {
				kinds = append(kinds, c.Alert)
			}
			names[c.Alert] = append(names[c.Alert], c.Name)
		}
	}
	var out []string
	for _, k := range kinds {
		l := names[k]
		more := ""
		if len(l) > 5 {
			more, l = fmt.Sprintf(" e mais %d", len(l)-5), l[:5]
		}
		out = append(out, strings.ToUpper(k[:1])+k[1:]+": "+strings.Join(l, ", ")+more)
	}
	return texto.Clip(strings.Join(out, "\n"), 1500)
}

func init() {
	template.Must(pages.New("provisionamento-bancada").Parse(`{{define "bancada-corpo"}}<div class="bancada{{if .TV}} bancada-tv{{end}}">
<header class="maq-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Todos os computadores em andamento, no ponto em que estão. {{if .Paused}}Recarga pausada.{{else}}A página se atualiza a cada minuto.{{end}} Lida em {{.AsOf}}.{{if .Alerts}} <b class="bancada-aviso">{{.Alerts}} {{if eq .Alerts 1}}pede{{else}}pedem{{end}} atenção.</b>{{end}}</p></div><div class="maq-acoes">{{if .TV}}<a class="btn" href="/painel/provisionamento/bancada">Sair do modo TV</a>{{else}}<a class="btn" href="/painel/provisionamento/bancada?tv=1">Modo TV</a><a class="btn" href="/painel/provisionamento/bancada{{if not .Paused}}?pausa=1{{end}}">{{if .Paused}}Voltar a atualizar{{else}}Pausar{{end}}</a>{{end}}</div></header>
{{if not .TV}}{{template "pv-abas" (abasProvisionamento "bancada")}}{{end}}
<div class="bancada-quadro">{{range .Lanes}}<section aria-label="{{.Title}}"><h2>{{.Title}} <span class="muted">({{.Total}})</span></h2><p class="muted">{{.Hint}}</p>{{if .Cards}}<ul>{{range .Cards}}<li{{if .Alert}} class="atencao"{{end}}><a href="{{.Href}}">{{.Name}}</a>{{if .Tombo}} <small class="muted">tombo {{.Tombo}}</small>{{end}}{{if .Alert}}<strong>{{.Alert}}</strong>{{end}}<small>{{.Since}}{{if .Note}} · {{.Note}}{{end}}</small><small class="muted">{{.Image}}</small>{{if .Place}}<small class="muted">{{.Place}}</small>{{end}}{{if .Person}}<small class="muted">{{.Person}}</small>{{end}}</li>{{end}}</ul>{{if .More}}<p class="muted">e mais {{.More}}</p>{{end}}{{else}}<p class="bancada-vazio muted">Nenhum.</p>{{end}}</section>{{end}}</div>
{{if .Pace}}<div class="card" id="tempos"><div class="card-cab"><h2>Quanto tempo leva</h2><span class="muted">{{.Sample}} {{if eq .Sample 1}}entregue{{else}}entregues{{end}} nos últimos 90 dias, pela mediana</span></div><ul class="kpis">{{range .Pace}}<li class="kpi"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val">{{.Value}}</span><span class="kpi-sub">{{.Hint}}</span></li>{{end}}</ul></div>{{end}}</div>{{end}}{{define "provisionamento-bancada-tv"}}<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>{{.Title}} · {{.Brand}}</title>{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}}">{{end}}` + faviconLink + `
` + styleLink + `</head><body class="tv"><main id="conteudo">{{template "bancada-corpo" .}}</main></body></html>{{end}}{{template "topo" .}}{{template "bancada-corpo" .}}{{template "fim"}}`))
}
