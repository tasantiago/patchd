package userapp

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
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

	ChangesHref string
	Changes     *changesPage
}

// changesPage: "O que mudou neste computador", por dia.
type changesPage struct {
	Back, Error string
	Since       string // o dia, quando a TI não tem registro dos 30 inteiros
	Days        []changesDay
	More        int
}

type changesDay struct {
	Label string
	Rows  []changeRow
}

type changeRow struct{ When, Title, Detail, By string }

// seeChanges: ver=mudancas, na aba do computador.
const seeChanges = "mudancas"

var changeBy = map[string]string{protocol.ChangeByIT: "pela equipe de TI", protocol.ChangeByYou: "a seu pedido", protocol.ChangeByOther: "a pedido de outra pessoa"}

func (a *App) changesHref(resp localapi.Response) string {
	if resp.Catalog == nil || !resp.Catalog.Changes || resp.Catalog.MyComputer == "" {
		return ""
	}
	return a.base() + "?aba=" + tabMine + "&ver=" + seeChanges
}

func (a *App) changesPage(ctx context.Context) *changesPage {
	p := &changesPage{Back: a.base() + "?aba=" + tabMine}
	r, err := a.Call(ctx, localapi.Request{Op: localapi.OpChanges})
	if err != nil || !r.OK || r.Changes == nil {
		p.Error = "Não foi possível ler agora. Tente de novo em alguns minutos."
		return p
	}
	p.More = r.Changes.More
	if s := r.Changes.Since; s != nil {
		p.Since = s.In(a.loc()).Format("02/01/2006")
	}
	today := a.now().In(a.loc())
	for _, c := range r.Changes.Changes {
		at := c.At.In(a.loc())
		label := at.Format("02/01/2006")
		switch label {
		case today.Format("02/01/2006"):
			label = "Hoje"
		case today.AddDate(0, 0, -1).Format("02/01/2006"):
			label = "Ontem"
		}
		if n := len(p.Days); n == 0 || p.Days[n-1].Label != label {
			p.Days = append(p.Days, changesDay{Label: label})
		}
		d := &p.Days[len(p.Days)-1]
		d.Rows = append(d.Rows, changeRow{When: at.Format("15:04"), Title: clip(c.Title, 300), Detail: clip(c.Detail, 600), By: changeBy[c.By]})
	}
	return p
}

var mineActions = map[string]string{tabHelp: "Pedir ajuda", tabReboot: "Escolher a hora"}

// minePage preenche a aba (e o "!" do menu, só com ela aberta: a leitura leva alguns segundos).
func (a *App) minePage(ctx context.Context, d *pageData, resp localapi.Response, q url.Values) {
	if d.Error != "" || resp.Catalog == nil || resp.Catalog.MyComputer == "" {
		if d.Tab == tabMine && d.Error == "" {
			d.Tab = tabUpdates // o servidor não oferece
		}
		return
	}
	t := tab{ID: tabMine, Label: "Meu computador"}
	if href := a.changesHref(resp); d.Tab == tabMine && href != "" && q.Get("ver") == seeChanges {
		d.Mine = &minePage{Changes: a.changesPage(ctx)}
	} else if d.Tab == tabMine {
		p := &minePage{Head: "Não foi possível conferir este computador agora. Tente de novo em alguns minutos.", Class: "atencao"}
		if r, err := a.Call(ctx, localapi.Request{Op: localapi.OpMyComputer}); err == nil && r.OK && r.MyComputer != nil {
			p = a.mineView(r.MyComputer, d)
			t.Alert = p.Class == "atencao"
		}
		p.ChangesHref = href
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

var mineTmpl = `{{define "computador"}}{{with .Mine}}{{with .Changes}}<section class="mudancas"><a class="volta" href="{{.Back}}">‹ Meu computador</a><h1>O que mudou neste computador</h1>
{{if .Error}}<p class="aviso atencao" role="status">{{.Error}}</p>{{else if .Days}}<p class="nota">{{if .Since}}Desde {{.Since}}, até onde o registro alcança, do mais novo para o mais antigo.{{else}}Nos últimos 30 dias, do mais novo para o mais antigo.{{end}}</p>
{{range .Days}}<h2>{{.Label}}</h2><ul class="lista">{{range .Rows}}<li><div><strong>{{.Title}}</strong>{{if .Detail}}<span class="det">{{.Detail}}</span>{{end}}{{if .By}}<span class="ver">{{.By}}</span>{{end}}</div><time class="hora">{{.When}}</time></li>{{end}}</ul>{{end}}
{{if .More}}<p class="nota">E mais {{.More}}, mais antigas.</p>{{end}}<p class="nota">O horário indica quando o computador informou a mudança. Atualizações automáticas e ações feitas fora do PatchD podem aparecer sem responsável.</p>
{{else}}<p class="aviso sucesso" role="status">Nada mudou neste computador {{if .Since}}desde {{.Since}}, até onde o registro alcança{{else}}nos últimos 30 dias{{end}}.</p>{{end}}</section>
{{else}}<section class="meu-computador">
  <div class="central-titulo"><span aria-hidden="true">{{template "icone" "computador"}}</span><h1>Meu computador</h1></div>
  <p class="aviso {{.Class}}" role="status">` + ui.IcFrota + `<strong>{{.Head}}</strong></p>
  {{if .Todo}}
  <ul class="lista">{{range .Todo}}
    <li><div><strong>{{.Title}}</strong>{{if .Do}}<span class="det">{{.Do}}</span>{{end}}</div>
      {{if .Href}}<a class="btn-ir" href="{{.Href}}">{{.Action}}</a>{{else if eq .Class "atencao"}}<span class="selo atencao">precisa de você</span>{{end}}
    </li>
  {{end}}</ul>
  {{end}}
  {{if .Fine}}<h2>Em ordem</h2><ul class="em-ordem">{{range .Fine}}<li>✓ {{.}}</li>{{end}}</ul>{{end}}
  {{if .ChangesHref}}<a class="ver-mudancas" href="{{.ChangesHref}}">` + ui.IcAuditoria + `<span>O que mudou neste computador nos últimos 30 dias</span>` + ui.IcAbaixo + `</a>{{end}}
  <p class="nota">Só você vê esta página, e nada dela é enviado. Quando você pede ajuda, a equipe de TI pode conferir o mesmo pelo diagnóstico.</p>
</section>{{end}}{{end}}{{end}}`

const changesCSS = `
.meu-computador,.mudancas{overflow-wrap:anywhere}
.meu-computador .aviso{display:flex;align-items:center;gap:.7rem;padding:1rem;border-radius:12px}
.meu-computador .ic{width:1.4rem;height:1.4rem;flex:none}
.meu-computador .lista li{flex-wrap:wrap;gap:.5rem 1rem}
.meu-computador .lista li>div{flex:1 1 17rem}
.meu-computador .det{font-size:.9rem}
.meu-computador .em-ordem{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(18rem,100%),1fr));gap:.55rem;line-height:1.45}
.meu-computador .em-ordem li{font-size:.89rem;padding:.7rem .85rem;border-radius:10px;background:#ecf9f3;color:#136146}
.meu-computador .ver-mudancas{display:flex;align-items:center;gap:.8rem;padding:.85rem 1rem;margin-top:1rem;border-radius:12px;color:var(--azul);font-weight:600;text-decoration:none;background:#f4f8ff;border:1px solid var(--borda)}
.meu-computador .ver-mudancas:hover{border-color:var(--azul)}
.meu-computador .ver-mudancas .ic:last-child{width:1rem;height:1rem;transform:rotate(-90deg);margin-left:auto}
.mudancas .volta{display:inline-block;margin-bottom:.75rem;font-weight:600;font-size:.9rem;text-decoration:none}
.mudancas .volta:hover{text-decoration:underline}
.mudancas h2{margin:1.35rem 0 .45rem;color:var(--texto)}
.mudancas .lista{margin-left:.45rem;border-left:2px solid var(--borda)}
.mudancas .lista li{position:relative;align-items:baseline;gap:.5rem 1rem;padding:.65rem 0 .65rem 1.35rem;border-top:0}
.mudancas .lista li::before{content:"";position:absolute;top:1rem;left:calc(-.375rem - 1px);width:.75rem;height:.75rem;border-radius:50%;background:var(--azul)}
.mudancas strong{font-weight:600}
.mudancas .hora{flex:none;color:var(--muted);font-size:.84rem;font-variant-numeric:tabular-nums}
@media(max-width:500px){
.meu-computador .btn-ir{width:100%;text-align:center}
.mudancas .lista li{display:flex;flex-direction:column;gap:.2rem}.mudancas .hora{order:-1}
}
`
