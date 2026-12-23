package userapp

import (
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// Os sistemas da instituição (docs/sistemas.md): a pessoa vê que o sistema está fora do ar, e que a TI já
// sabe, antes de ligar. Quem confere é o servidor; aqui só se mostra.

const tabSystems = "sistemas"

// IcSistemas: dois aparelhos ligados por uma linha.
var IcSistemas = ui.Icon(`<rect x="3" y="4" width="18" height="6" rx="1.5"/><rect x="3" y="14" width="18" height="6" rx="1.5"/><path d="M7 7h.01M7 17h.01M12 10v4"/>`)

type systemItem struct{ Name, Detail, Label, Class string }

type systemsPage struct {
	List []systemItem
	Down int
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
		if s.State == protocol.SystemDown {
			p.Down++
		}
	}
	d.Support = append(d.Support, tab{ID: tabSystems, Label: "Sistemas", Alert: p.Down > 0})
	if d.Tab == tabSystems {
		d.Systems = p
	}
}

func (a *App) systemItems(list []protocol.SelfServiceSystem) (out []systemItem) {
	now := a.now().In(a.loc())
	for _, s := range list {
		v := systemItem{Name: clip(s.Name, 80), Label: "no ar", Class: "sucesso"}
		switch s.State {
		case protocol.SystemUp:
		case protocol.SystemSlow:
			v.Label, v.Class, v.Detail = "lento", "atencao", "Está respondendo devagar agora. Espere um pouco antes de repetir a operação."
		case protocol.SystemDown:
			v.Label, v.Class, v.Detail = "fora do ar", "erro", "A equipe de TI já sabe."
			if s.Since != nil {
				at := s.Since.In(a.loc())
				when := at.Format("15:04")
				if at.YearDay() != now.YearDay() || at.Year() != now.Year() {
					when = at.Format("02/01 15:04")
				}
				v.Detail = "Desde " + when + ". " + v.Detail
			}
			v.Detail = strings.TrimSpace(v.Detail + " " + clip(s.Hint, protocol.MaxSystemHint))
		default:
			v.Label, v.Class = "sem informação agora", "neutro"
		}
		out = append(out, v)
	}
	return out
}

const systemsTmpl = `{{define "sistemas"}}{{with .Systems}}<section><h1>Os sistemas estão no ar?</h1>
<p class="aviso {{if .Down}}atencao{{else}}sucesso{{end}}" role="status">{{if eq .Down 1}}Um sistema está fora do ar. A equipe de TI já sabe: não precisa ligar.{{else if .Down}}{{.Down}} sistemas estão fora do ar. A equipe de TI já sabe: não precisa ligar.{{else}}Nenhum sistema fora do ar agora.{{end}}</p>
<ul class="lista">{{range .List}}<li><div><strong>{{.Name}}</strong>{{if .Detail}}<span class="det">{{.Detail}}</span>{{end}}</div><span class="selo {{.Class}}">{{.Label}}</span></li>{{end}}</ul>
<p class="nota">Conferido pelo servidor da TI a cada minuto. Se está no ar aqui e não abre para você, o problema pode estar neste computador ou na rede daqui.</p></section>{{end}}{{end}}`
