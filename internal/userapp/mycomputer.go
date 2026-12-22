package userapp

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
)

// "Meu computador" (docs/meu-computador.md): o que está para atrapalhar o trabalho da pessoa, dito
// antes e sem termos técnicos. O agente lê e responde só a ela; o servidor diz se a aba existe e se o
// ícone avisa.

const tabMine = "computador"

// ComputerEvery: de quanto em quanto tempo o ícone olha se há algo a avisar.
const ComputerEvery = 4 * time.Hour

type mineItem struct {
	Title, Do, Class, Href, Action string
}

type minePage struct {
	Head  string
	Class string
	Todo  []mineItem
	Fine  []string
}

var mineActions = map[string]string{tabHelp: "Pedir ajuda", tabReboot: "Escolher a hora"}

// minePage preenche a aba (e o "!" do menu, só com ela aberta: a leitura leva alguns segundos).
func (a *App) minePage(ctx context.Context, d *pageData, resp localapi.Response) {
	if d.Error != "" || resp.Catalog == nil || resp.Catalog.MyComputer == "" {
		if d.Tab == tabMine && d.Error == "" {
			d.Tab = tabUpdates // o servidor não oferece
		}
		return
	}
	t := tab{ID: tabMine, Label: "Meu computador"}
	if d.Tab == tabMine {
		p := &minePage{Head: "Não foi possível conferir este computador agora. Tente de novo em alguns minutos.", Class: "atencao"}
		if r, err := a.Call(ctx, localapi.Request{Op: localapi.OpMyComputer}); err == nil && r.OK && r.MyComputer != nil {
			p = a.mineView(r.MyComputer, d)
			t.Alert = p.Class == "atencao"
		}
		d.Mine = p
	}
	d.Computer = append(d.Computer, t)
}

func (a *App) mineView(m *protocol.MyComputer, d *pageData) *minePage {
	p := &minePage{}
	act := 0
	for _, it := range m.Items {
		if it.Level == protocol.MyFine {
			p.Fine = append(p.Fine, it.Title)
			continue
		}
		v := mineItem{Title: it.Title, Do: it.Do, Class: "neutro"}
		if it.Level == protocol.MyAct {
			act++
			v.Class = "atencao"
		}
		// O botão só leva a uma aba que existe para esta pessoa.
		if label := mineActions[it.Tab]; label != "" && (it.Tab == tabHelp && d.Support != nil || it.Tab == tabReboot && d.Reboot != nil && d.Reboot.Options != nil) {
			v.Href, v.Action = a.base()+"?aba="+it.Tab, label
		}
		if it.ID == "disco" && a.Space != nil {
			v.Href, v.Action = a.base()+"?aba="+tabSpace, "Liberar espaço"
		}
		p.Todo = append(p.Todo, v)
	}
	switch {
	case act == 1:
		p.Head, p.Class = "Uma coisa precisa de você", "atencao"
	case act > 1:
		p.Head, p.Class = fmt.Sprintf("%d coisas precisam de você", act), "atencao"
	case len(p.Todo) > 0:
		p.Head, p.Class = "Nada urgente. Quando puder, veja abaixo.", "andamento"
	default:
		p.Head, p.Class = "Tudo certo com este computador", "sucesso"
	}
	return p
}

// mineNotice: o balão. Um assunto, com o que fazer; vários, só os títulos.
func mineNotice(l []protocol.MyItem) (title, text string) {
	if len(l) == 1 {
		return "Seu computador", l[0].Title + ". " + l[0].Do
	}
	titles := make([]string, len(l))
	for i, it := range l {
		titles[i] = it.Title
	}
	return "Seu computador", strings.Join(titles, "; ") + ". Clique para ver o que fazer."
}

// WatchComputer avisa pelo ícone do que precisa de ação, se o administrador ligou os avisos: cada
// assunto uma vez por dia, nos dias que o agente marca (MyItem.Notify).
func (a *App) WatchComputer(ctx context.Context, first, every time.Duration, out chan<- Notice) {
	said := map[string]string{} // assunto → dia
	wait := first
	for {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = every
		cctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
		var list []protocol.MyItem
		if c, err := a.Call(cctx, localapi.Request{Op: localapi.OpCatalog}); err == nil && c.OK && c.Catalog != nil && c.Catalog.MyComputer == protocol.MyComputerBalloon {
			if r, err := a.Call(cctx, localapi.Request{Op: localapi.OpMyComputer}); err == nil && r.OK && r.MyComputer != nil {
				list = r.MyComputer.Items
			}
		}
		cancel()
		today := a.now().In(a.loc()).Format(time.DateOnly)
		var n Notice
		for _, it := range list {
			if it.Notify && said[it.ID] != today {
				n.Mine = append(n.Mine, it)
			}
		}
		if len(n.Mine) == 0 {
			continue
		}
		select {
		case out <- n:
			for _, it := range n.Mine {
				said[it.ID] = today
			}
		case <-ctx.Done():
			return
		case <-time.After(time.Minute): // o ícone não leu: fica para a próxima
		}
	}
}

const mineTmpl = `{{define "computador"}}{{with .Mine}}<section><h1>Meu computador</h1>
<p class="aviso {{.Class}}" role="status">{{.Head}}</p>
{{if .Todo}}<ul class="lista">{{range .Todo}}<li><div><strong>{{.Title}}</strong><span class="det">{{.Do}}</span></div>{{if .Href}}<a class="btn-ir" href="{{.Href}}">{{.Action}}</a>{{else if eq .Class "atencao"}}<span class="selo atencao">precisa de você</span>{{end}}</li>{{end}}</ul>{{end}}
{{if .Fine}}<h2>Em ordem</h2><ul class="em-ordem">{{range .Fine}}<li>✓ {{.}}</li>{{end}}</ul>{{end}}
<p class="nota">Só você vê esta página, e nada dela é enviado. Quando você pede ajuda, a equipe de TI pode conferir o mesmo pelo diagnóstico.</p></section>{{end}}{{end}}`
