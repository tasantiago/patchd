package userapp

import (
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// Os sistemas da instituição (docs/sistemas.md): a pessoa vê que o sistema está fora do ar, e que a TI já
// sabe, antes de ligar. Quem confere é o servidor; aqui só se mostra.

const tabSystems = "sistemas"

// IcSistemas: dois aparelhos ligados por uma linha.
var IcSistemas = ui.Icon(`<rect x="3" y="4" width="18" height="6" rx="1.5"/><rect x="3" y="14" width="18" height="6" rx="1.5"/><path d="M7 7h.01M7 17h.01M12 10v4"/>`)

type systemItem struct{ Name, Detail, Label, Class string }

// systemsPage. Down: quantos caíram de surpresa; Maint: quantos estão parados, em manutenção programada.
type systemsPage struct {
	List                       []systemItem
	Down, Maint, Slow, Unknown int
}

func (a *App) systemsPage(d *pageData, list []protocol.SelfServiceSystem) {
	if len(list) == 0 {
		if d.Tab == tabSystems && d.Error == "" {
			d.Tab = tabUpdates
		}
		return
	}
	p := &systemsPage{List: a.systemItems(list)}
	for _, s := range list {
		if _, until, _ := systemNews(s); s.State == protocol.SystemDown && until != nil {
			p.Maint++
		} else if s.State == protocol.SystemDown {
			p.Down++
		} else if s.State == protocol.SystemSlow {
			p.Slow++
		} else if s.State != protocol.SystemUp {
			p.Unknown++
		}
	}
	d.Support = append(d.Support, tab{ID: tabSystems, Label: "Sistemas", Alert: p.Down > 0})
	if d.Tab == tabSystems {
		d.Systems = p
	}
}

// systemNews: desde quando o sistema está fora, até quando vai a manutenção (se é ela), e o que a TI escreveu.
func systemNews(s protocol.SelfServiceSystem) (since, until *time.Time, hint string) {
	if m := s.Maint; m != nil && m.Now {
		return s.Since, &m.Until, clip(m.Note, protocol.MaxSystemHint)
	}
	return s.Since, nil, clip(s.Hint, protocol.MaxSystemHint)
}

// clock: a hora e, se não é hoje, o dia.
func (a *App) clock(at time.Time) string {
	at, now := at.In(a.loc()), a.now().In(a.loc())
	if at.YearDay() != now.YearDay() || at.Year() != now.Year() {
		return at.Format("02/01 15:04")
	}
	return at.Format("15:04")
}

// maintenance: a que vem, ou a de agora num sistema que ainda responde.
func (a *App) maintenance(m *protocol.SystemMaintenance) string {
	from, until, now := m.From.In(a.loc()), m.Until.In(a.loc()), a.now().In(a.loc())
	const day = "02/01/2006"
	when := "de " + from.Format("02/01 15:04") + " a " + until.Format("02/01 15:04")
	if from.Format(day) == until.Format(day) {
		when = from.Format("02/01") + ", das " + from.Format("15:04") + " às " + until.Format("15:04")
		switch from.Format(day) {
		case now.Format(day):
			when = "hoje" + when[len("02/01"):]
		case now.AddDate(0, 0, 1).Format(day):
			when = "amanhã" + when[len("02/01"):]
		}
	}
	if m.Now {
		return "Em manutenção programada até " + a.clock(m.Until) + ": pode parar a qualquer momento."
	}
	return "Manutenção programada " + when + "."
}

func (a *App) systemItems(list []protocol.SelfServiceSystem) (out []systemItem) {
	for _, s := range list {
		since, until, hint := systemNews(s)
		v := systemItem{Name: clip(s.Name, 80), Label: "no ar", Class: "sucesso"}
		switch s.State {
		case protocol.SystemUp:
		case protocol.SystemSlow:
			v.Label, v.Class, v.Detail = "lento", "atencao", "Está respondendo devagar agora. Espere um pouco antes de repetir a operação."
		case protocol.SystemDown:
			v.Label, v.Class, v.Detail = "fora do ar", "erro", "A equipe de TI já sabe."
			if until != nil {
				v.Label, v.Class, v.Detail = "em manutenção", "atencao", "Programada pela equipe de TI, até "+a.clock(*until)+"."
			} else if since != nil {
				v.Detail = "Desde " + a.clock(*since) + ". " + v.Detail
			}
			v.Detail = strings.TrimSpace(v.Detail + " " + hint)
		default:
			v.Label, v.Class = "sem informação agora", "neutro"
		}
		if m := s.Maint; m != nil && (s.State != protocol.SystemDown || !m.Now) {
			v.Detail = strings.TrimSpace(v.Detail + " " + a.maintenance(m) + " " + clip(m.Note, protocol.MaxSystemHint))
		}
		out = append(out, v)
	}
	return out
}

const systemsTmpl = `{{define "sistemas"}}{{with .Systems}}<section><div class="central-titulo"><span aria-hidden="true">{{template "icone" "sistemas"}}</span><h1>Os sistemas estão no ar?</h1></div>
<p class="aviso {{if or .Down .Maint .Slow .Unknown}}atencao{{else}}sucesso{{end}}" role="status">{{if eq .Down 1}}Um sistema está fora do ar. A equipe de TI já sabe: não precisa ligar.{{else if .Down}}{{.Down}} sistemas estão fora do ar. A equipe de TI já sabe: não precisa ligar.{{else if eq .Maint 1}}Um sistema está em manutenção programada: veja abaixo até quando.{{else if .Maint}}{{.Maint}} sistemas estão em manutenção programada: veja abaixo até quando.{{else if or .Slow .Unknown}}Confira os sistemas abaixo.{{else}}Nenhum sistema fora do ar agora.{{end}}{{if .Slow}} {{if eq .Slow 1}}Um sistema está lento.{{else}}{{.Slow}} sistemas estão lentos.{{end}}{{end}}{{if .Unknown}} {{if eq .Unknown 1}}Um sistema está sem informação recente.{{else}}{{.Unknown}} sistemas estão sem informação recente.{{end}}{{end}}</p>
<ul class="sistemas-ti">{{range .List}}<li class="sistema-{{.Class}}"><strong>{{.Name}}</strong><span class="selo {{.Class}}">{{.Label}}</span>{{if .Detail}}<span class="det">{{.Detail}}</span>{{end}}</li>{{end}}</ul>
<p class="nota">Conferido pelo servidor da TI a cada minuto. Se está no ar aqui e não abre para você, o problema pode estar neste computador ou na rede daqui.</p></section>{{end}}{{end}}`
