package userapp

import (
	"context"
	"html/template"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// "Como fazer" (docs/como-fazer.md): os guias curtos da TI. A pessoa pesquisa, diz se ajudou, e o
// pedido de ajuda que combina com um guia já o mostra. A busca é aqui: o que ela procura não sai do
// computador.

const tabGuides = "guias"

// maxMaybe: quantos guias um pedido mostra.
const maxMaybe = 2

// IcGuias: o livro aberto.
var IcGuias = ui.Icon(`<path d="M12 6.5C10 5 7.5 4.5 4 4.5v13c3.5 0 6 .5 8 2 2-1.5 4.5-2 8-2v-13c-3.5 0-6 .5-8 2Z"/><path d="M12 6.5v13"/>`)

type guideLink struct{ Title, Href string }

type guideView struct {
	ID             int64
	Title, Subject string
	Text           template.HTML // escapado por linkify
	Voted          string
	Open           bool
}

type guidesPage struct {
	Search, Clear string
	Total         int
	List          []guideView
	Help          bool // dá para pedir ajuda daqui
	Error         bool
}

var guideURL = regexp.MustCompile(`https://[^\s<>"'“”]+`)

// linkify escapa o texto e transforma os endereços https em links. Só https, e o endereço também é
// escapado: o guia não consegue pôr outra coisa na página.
func linkify(s string) template.HTML {
	var b strings.Builder
	at := 0
	for _, m := range guideURL.FindAllStringIndex(s, -1) {
		link := strings.TrimRight(s[m[0]:m[1]], ".,;:!?)")
		u, err := url.Parse(link)
		if err != nil || u.Host == "" || u.User != nil {
			continue
		}
		b.WriteString(template.HTMLEscapeString(s[at:m[0]]))
		e := template.HTMLEscapeString(link)
		b.WriteString(`<a href="` + e + `" target="_blank" rel="noopener noreferrer">` + e + `</a>`)
		at = m[0] + len(link)
	}
	b.WriteString(template.HTMLEscapeString(s[at:]))
	return template.HTML(b.String()) // #nosec G203 -- tudo o que entra passou por HTMLEscapeString
}

// readGuides lê os guias; sem o servidor, os que ficaram guardados (offline.go).
func (a *App) readGuides(ctx context.Context) ([]helpdesk.Guide, map[int64]string, bool) {
	r := localapi.Response{Code: localapi.CodeUnavailable}
	var err error
	if !a.lost() {
		r, err = a.Call(ctx, localapi.Request{Op: localapi.OpGuides})
	}
	switch {
	case noAnswer(r, err):
		if r.Guides = a.recallGuides(); len(r.Guides) == 0 {
			return nil, nil, false
		}
	case !r.OK:
		return nil, nil, false
	default:
		a.rememberGuides(r.Guides)
	}
	list, voted := make([]helpdesk.Guide, 0, len(r.Guides)), map[int64]string{}
	for _, g := range r.Guides {
		list, voted[g.ID] = append(list, helpdesk.Guide{ID: g.ID, Title: g.Title, Text: g.Text, Category: g.Category}), g.Voted
	}
	return list, voted, true
}

// guidesPage preenche a aba e, na de ajuda, os guias que combinam com os pedidos que ninguém pegou.
func (a *App) guidesPage(ctx context.Context, d *pageData, resp localapi.Response, q url.Values) {
	if d.Error != "" && !d.Offline || resp.Catalog == nil || resp.Catalog.Guides == 0 {
		if d.Tab == tabGuides && d.Error == "" {
			d.Tab = tabUpdates // sem guias, sem aba
		}
		return
	}
	d.Support = append([]tab{{ID: tabGuides, Label: "Como fazer"}}, d.Support...)
	switch {
	case d.Tab == tabHelp && d.Help != nil:
		d.Help.Guides = a.base() + "?aba=" + tabGuides
		waiting := false
		for _, t := range d.Help.Open {
			waiting = waiting || t.Waiting
		}
		if !waiting {
			return
		}
		list, _, _ := a.readGuides(ctx)
		for i := range d.Help.Open {
			t := &d.Help.Open[i]
			if !t.Waiting {
				continue
			}
			for _, g := range helpdesk.MatchGuides(t.Subject, t.Text, list, maxMaybe) {
				t.Maybe = append(t.Maybe, guideLink{Title: g.Title, Href: a.guideHref(g.ID)})
			}
		}
	case d.Tab == tabGuides:
		p := &guidesPage{Help: !d.Offline && (d.Desk != nil || resp.Catalog.Help != nil), Clear: a.base() + "?aba=" + tabGuides, Search: clip(strings.Join(strings.Fields(q.Get("busca")), " "), maxStoreSearch)}
		list, voted, ok := a.readGuides(ctx)
		p.Error, p.Total = !ok, len(list)
		open, _ := strconv.ParseInt(q.Get("guia"), 10, 64)
		found := helpdesk.SearchGuides(p.Search, list)
		for _, g := range found {
			v := guideView{ID: g.ID, Title: g.Title, Subject: protocol.HelpCategoryLabel(g.Category), Text: linkify(g.Text), Voted: voted[g.ID], Open: g.ID == open || len(found) == 1}
			if g.ID == open { // o que a pessoa veio ler, na frente
				p.List = append([]guideView{v}, p.List...)
				continue
			}
			p.List = append(p.List, v)
		}
		d.Guides = p
	}
}

func (a *App) guideHref(id int64) string {
	return a.base() + "?aba=" + tabGuides + "&guia=" + strconv.FormatInt(id, 10)
}

// guideVote: POST guia-ajudou (id, ajudou). Não ajudou: a página vai para o pedido de ajuda.
func (a *App) guideVote(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	id, err := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
	vote := r.PostForm.Get("ajudou")
	if err != nil || id <= 0 || vote != "sim" && vote != "nao" {
		http.Error(w, "guia inválido", http.StatusBadRequest)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	resp, err := a.Call(ctx, localapi.Request{Op: localapi.OpGuideVote, ID: id, Action: vote})
	f, back := &flash{"atencao", "A resposta não foi registrada."}, a.guideHref(id)
	switch {
	case err != nil:
	case !resp.OK && resp.Code == localapi.CodeInvalid:
		f.Text = sentence(resp.Error)
	case !resp.OK:
		f.Text = userError(resp)
	case resp.Result != nil && resp.Result.Status == protocol.SelfServiceGuideVoted:
		f = &flash{"sucesso", resp.Result.Message}
		if vote == "nao" && r.PostForm.Get("pedir") == "1" {
			f = &flash{"andamento", "Obrigado por avisar. Conte à TI o que aconteceu."}
			back = a.base() + "?aba=" + tabHelp + "#pedir"
		}
	case resp.Result != nil && resp.Result.Message != "":
		f.Text = resp.Result.Message
	}
	a.mu.Lock()
	a.flash = f
	a.mu.Unlock()
	http.Redirect(w, r, back, http.StatusSeeOther)
}

var guidesTmpl = `{{define "guias"}}{{with .Guides}}<section class="central-guias"><h1>Como fazer</h1>
{{if .Error}}<p class="aviso atencao" role="status">Não foi possível ler os guias agora. Tente de novo em alguns minutos.</p>
{{else}}<p class="nota">Passo a passo escrito pela sua equipe de TI.</p>
<form class="busca-loja" role="search" method="get" action="{{$.Base}}"><input type="hidden" name="aba" value="guias"><input type="search" name="busca" value="{{.Search}}" maxlength="60" placeholder="Ex.: impressora, senha, wi-fi" aria-label="Buscar nos guias"><button type="submit">Buscar</button>{{if .Search}} <a href="{{.Clear}}">Ver todos</a>{{end}}</form>
{{if .List}}{{if .Search}}<p class="nota" role="status">Mostrando {{len .List}} de {{.Total}} {{if eq .Total 1}}guia{{else}}guias{{end}}</p>{{end}}
<ul class="guias">{{range .List}}<li><details{{if .Open}} open{{end}}><summary><span>{{.Title}}</span><span class="ver">{{.Subject}}</span>` + ui.IcAbaixo + `</summary><p class="passos">{{.Text}}</p>
{{if $.Offline}}{{else if .Voted}}<p class="nota">{{if eq .Voted "sim"}}Você disse que este guia ajudou.{{else}}Você disse que este guia não ajudou.{{end}}</p>{{else}}<form method="post" action="{{$.Base}}guia-ajudou"><input type="hidden" name="id" value="{{.ID}}">{{if $.Guides.Help}}<input type="hidden" name="pedir" value="1">{{end}}<span class="nota">Resolveu?</span><button class="sec" type="submit" name="ajudou" value="sim">Sim</button><button class="sec" type="submit" name="ajudou" value="nao">Não{{if $.Guides.Help}}, quero pedir ajuda{{end}}</button></form>{{end}}</details></li>{{end}}</ul>
{{else}}<p class="vazio">Nada com “{{.Search}}”. Tente outra palavra{{if .Help}}, ou <a href="{{$.Base}}?aba=ajuda">peça ajuda à TI</a>{{end}}.</p>{{end}}{{end}}</section>{{end}}{{end}}`
