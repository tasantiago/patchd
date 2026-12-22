package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// "Como fazer" (docs/como-fazer.md): os guias que a TI escreve no painel. A Central mostra, pesquisa e
// pergunta se ajudou; a página do pedido oferece os que combinam.

const (
	guidesPage     = "/painel/atendimento/guias"
	guidesInTicket = 2
	// guidesMaxBytes: o agente lê respostas de até 1 MB, já com o JSON.
	guidesMaxBytes = 600 << 10
)

// selfServiceGuides: POST /api/v1/agent/selfservice/guides.
func (a *api) selfServiceGuides(w http.ResponseWriter, r *http.Request, _ string) {
	var u protocol.SelfServiceUser
	if !decodeJSON(w, r, &u) {
		return
	}
	if err := u.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_user", err.Error())
		return
	}
	list, err := a.store.HelpGuides(r.Context())
	var votes map[int64]bool
	if err == nil {
		votes, err = a.store.HelpGuideVotes(r.Context(), u.Account)
	}
	if err != nil {
		a.internalError(w, r, "ler os guias", err)
		return
	}
	out := protocol.SelfServiceGuides{Guides: make([]protocol.SelfServiceGuide, 0, len(list))}
	size := 0
	for _, g := range list {
		if size += len(g.Title) + len(g.Text); size > guidesMaxBytes {
			a.logger.Warn("guias: os últimos não couberam na resposta à Central", "enviados", len(out.Guides), "total", len(list))
			break
		}
		x := protocol.SelfServiceGuide{ID: g.ID, Title: g.Title, Text: g.Text, Category: g.Category}
		if v, ok := votes[g.ID]; ok {
			if x.Voted = "nao"; v {
				x.Voted = "sim"
			}
		}
		out.Guides = append(out.Guides, x)
	}
	writeJSON(w, http.StatusOK, out)
}

// selfServiceGuideVote: POST /api/v1/agent/selfservice/guides/vote.
func (a *api) selfServiceGuideVote(w http.ResponseWriter, r *http.Request, _ string) {
	var v protocol.SelfServiceGuideVote
	if !decodeJSON(w, r, &v) {
		return
	}
	if err := v.Check(); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_help", err.Error())
		return
	}
	ok, err := a.store.VoteHelpGuide(r.Context(), v.ID, v.Account, v.Helped, a.now())
	if err != nil {
		a.internalError(w, r, "gravar a avaliação do guia", err)
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, helpRefused("Este guia não existe mais."))
		return
	}
	msg := "Obrigado: isso ajuda a TI a escrever guias melhores."
	if v.Helped {
		msg = "Que bom! Obrigado por avisar."
	}
	writeJSON(w, http.StatusOK, protocol.SelfServiceResponse{Status: protocol.SelfServiceGuideVoted, Message: msg})
}

type guideRow struct {
	helpdesk.Guide
	Subject, When, Edit string
}

type guidesView struct {
	pageBase
	Q                  string
	List               []guideRow
	Total              int
	Edit               helpdesk.Guide // o formulário
	Options            []struct{ ID, Label string }
	MaxTitle, MaxText  int
	MinTitle, MinText  int
	From               int64 // o pedido de onde o texto veio
	Votes, VotesHelped int
}

// guidesListPage: GET /painel/atendimento/guias?q=&editar=&de=.
func (a *api) guidesListPage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	v := guidesView{pageBase: a.base(r, "Como fazer", "atendimento"), Q: texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen), Options: protocol.HelpCategories,
		MaxTitle: protocol.MaxGuideTitle, MaxText: protocol.MaxGuideText, MinTitle: protocol.MinGuideTitle, MinText: protocol.MinGuideText}
	list, err := a.store.HelpGuides(ctx)
	if err != nil {
		a.internalError(w, r, "ler os guias", err)
		return
	}
	v.Total = len(list)
	for _, g := range list {
		v.Votes, v.VotesHelped = v.Votes+g.Helped+g.Failed, v.VotesHelped+g.Helped
	}
	for _, g := range helpdesk.SearchGuides(v.Q, list) {
		v.List = append(v.List, guideRow{Guide: g, Subject: protocol.HelpCategoryLabel(g.Category), When: a.stamp(g.UpdatedAt), Edit: fmt.Sprintf("%s?editar=%d#guia", guidesPage, g.ID)})
	}
	v.Edit = helpdesk.Guide{Title: q.Get("titulo"), Text: q.Get("texto"), Category: q.Get("assunto")}
	if id, err := strconv.ParseInt(q.Get("editar"), 10, 64); err == nil {
		if i := slices.IndexFunc(list, func(g helpdesk.Guide) bool { return g.ID == id }); i >= 0 && v.Edit.Title == "" {
			v.Edit = list[i]
		}
		v.Edit.ID = id
	}
	if id, err := strconv.ParseInt(q.Get("de"), 10, 64); err == nil && v.Admin && v.Edit.Title == "" && v.Edit.Text == "" {
		if v.Edit, err = a.guideFromTicket(ctx, id); err != nil {
			a.internalError(w, r, "ler o pedido de ajuda", err)
			return
		}
		v.From = id
	}
	switch {
	case q.Get("erro") != "":
		v.Error = "Nada foi gravado: " + shortError(q.Get("erro"), 200) + "."
	case q.Get("feito") != "":
		v.Flash = "Feito. A Central mostra na próxima vez que a pessoa abrir."
	}
	a.render(w, r, http.StatusOK, "guias", v)
}

// guideFromTicket começa um guia com o que resolveu o pedido. Só a solução: o texto da pessoa pode
// ter nome, ramal e outros dados dela.
func (a *api) guideFromTicket(ctx context.Context, id int64) (helpdesk.Guide, error) {
	t, evs, ok, err := a.store.HelpTicket(ctx, id)
	if err != nil || !ok {
		return helpdesk.Guide{}, err
	}
	g := helpdesk.Guide{Category: t.Category}
	for _, e := range evs {
		if e.Kind == helpdesk.Resolve {
			g.Text = e.Text
		}
	}
	return g, nil
}

// guideSaveAction: POST /painel/atendimento/guias/gravar (id, titulo, texto, assunto).
func (a *api) guideSaveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	g := helpdesk.Guide{Category: r.PostFormValue("assunto"), UpdatedAt: a.now(), By: s.Username}
	g.Title, g.Text = protocol.CleanSuggestion(r.PostFormValue("titulo"), r.PostFormValue("texto"))
	if v := r.PostFormValue("id"); v != "" && v != "0" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id < 0 {
			http.Error(w, "guia inválido", http.StatusBadRequest)
			return
		}
		g.ID = id
	}
	err := protocol.CheckGuide(g.Title, g.Text, g.Category)
	if err == nil {
		_, err = a.store.SaveHelpGuide(r.Context(), g)
		if err != nil && !errors.Is(err, store.ErrGuideExists) && !errors.Is(err, store.ErrGuideGone) && !errors.Is(err, store.ErrGuidesFull) {
			a.internalError(w, r, "gravar o guia", err)
			return
		}
	}
	if err != nil {
		back := url.Values{"erro": {err.Error()}, "titulo": {g.Title}, "texto": {g.Text}, "assunto": {g.Category}}
		if g.ID > 0 {
			back.Set("editar", strconv.FormatInt(g.ID, 10))
		}
		http.Redirect(w, r, guidesPage+"?"+back.Encode()+"#guia", http.StatusSeeOther)
		return
	}
	what := "incluído"
	if g.ID > 0 {
		what = "alterado"
	}
	a.audit(r, s, "ajuda.guia", g.Title, what)
	http.Redirect(w, r, guidesPage+"?feito=1", http.StatusSeeOther)
}

// guideDeleteAction: POST /painel/atendimento/guias/{id}/apagar.
func (a *api) guideDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := helpID(r)
	if !ok {
		http.NotFound(w, r)
		return
	}
	list, err := a.store.HelpGuides(r.Context())
	if err != nil {
		a.internalError(w, r, "ler os guias", err)
		return
	}
	if i := slices.IndexFunc(list, func(g helpdesk.Guide) bool { return g.ID == id }); i >= 0 {
		if _, err := a.store.DeleteHelpGuide(r.Context(), id); err != nil {
			a.internalError(w, r, "apagar o guia", err)
			return
		}
		a.audit(r, s, "ajuda.guia", list[i].Title, "apagado")
	}
	http.Redirect(w, r, guidesPage+"?feito=1", http.StatusSeeOther)
}

type ticketGuide struct {
	ID         int64
	Title, Use string
	Text       string
}

// guideReply: o texto que manda a pessoa ao guia.
func guideReply(person, title string) string {
	return helpdesk.Canned{Text: "Olá, {nome}. Veja na Central, em Como fazer, o guia “" + title + "”. Se não resolver, me diga aqui o que apareceu."}.Fill(person)
}

// ticketGuides: os guias que combinam com o pedido aberto.
func (a *api) ticketGuides(ctx context.Context, t helpdesk.Ticket) ([]ticketGuide, error) {
	list, err := a.store.HelpGuides(ctx)
	if err != nil {
		return nil, err
	}
	var out []ticketGuide
	for _, g := range helpdesk.MatchGuides(t.Category, t.Text, list, guidesInTicket) {
		out = append(out, ticketGuide{ID: g.ID, Title: g.Title, Text: g.Text, Use: fmt.Sprintf("/painel/atendimento/%d?guia=%d#atender", t.ID, g.ID)})
	}
	return out, nil
}

var _ = template.Must(pages.New("guias").Parse(`{{template "topo" .}}
<h1>Como fazer</h1>
<p class="muted">Guias curtos que quem usa os computadores pesquisa na Central, antes de pedir ajuda. Os que combinam com um pedido aparecem para a pessoa e para quem atende. {{if .Tickets}}<a href="/painel/atendimento">Pedidos de ajuda</a>{{else}}Também: <a href="/painel/avisos">Avisos</a> · <a href="/painel/atendimento/impressoras">Impressoras</a>{{end}}</p>
{{if .Votes}}<p>Em <b>{{.VotesHelped}}</b> de {{.Votes}} avaliações, o guia ajudou.</p>{{end}}
{{if .Total}}<div class="card"><form class="busca" method="get" action="/painel/atendimento/guias"><input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="buscar nos guias" aria-label="buscar guia"><button type="submit">Buscar</button></form>
{{if .List}}<ul class="guias">{{range .List}}<li><details><summary><b>{{.Title}}</b> <span class="muted">{{.Subject}}{{if .Helped}} · ajudou {{.Helped}}{{end}}{{if .Failed}} · não ajudou {{.Failed}}{{end}}</span>{{if .NeedsReview}} <span class="nivel-pill atencao">reveja o texto</span>{{end}}</summary><p class="help-texto">{{.Text}}</p><p class="muted">{{.By}}, {{.When}}</p>
{{if $.Admin}}<div class="acoes"><a class="btn sec" href="{{.Edit}}">Editar</a> <form method="post" action="/painel/atendimento/guias/{{.ID}}/apagar"><button class="perigo" type="submit">Apagar</button></form></div>{{end}}</details></li>{{end}}</ul>{{else}}<p class="vazio"><strong>Nenhum guia com “{{.Q}}”</strong></p>{{end}}</div>
{{else}}<p class="vazio"><strong>Nenhum guia ainda</strong>A aba Como fazer aparece na Central quando houver o primeiro. {{if .Tickets}}Comece pelo que mais se repete em <a href="/painel/atendimento/numeros">Números do atendimento</a>.{{else}}Comece pelo que mais se repete nos chamados.{{end}}</p>{{end}}
{{if .Admin}}<div class="card" id="guia"><div class="card-cab"><h2>{{if .Edit.ID}}Editar o guia{{else}}Novo guia{{end}}</h2>{{if .Edit.ID}}<a href="/painel/atendimento/guias">novo guia</a>{{end}}</div>
{{if .From}}<p class="aviso ok">O texto veio da solução do pedido nº {{.From}}. Reescreva para quem não é da TI, sem nome de pessoa.</p>{{end}}
<form class="formulario" method="post" action="/painel/atendimento/guias/gravar"><input type="hidden" name="id" value="{{.Edit.ID}}">
<div class="campo"><label for="gu-titulo">Título</label><input id="gu-titulo" name="titulo" minlength="{{.MinTitle}}" maxlength="{{.MaxTitle}}" value="{{.Edit.Title}}" required placeholder="Ex.: Instalar a impressora do corredor"></div>
<div class="campo"><label for="gu-assunto">Assunto</label><select id="gu-assunto" name="assunto" required><option value="">escolha</option>{{range .Options}}<option value="{{.ID}}"{{if eq .ID $.Edit.Category}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<div class="campo"><label for="gu-texto">Passo a passo</label><textarea id="gu-texto" name="texto" rows="8" minlength="{{.MinText}}" maxlength="{{.MaxText}}" required placeholder="1. Clique em Iniciar e escreva “impressoras”.&#10;2. Escolha a do seu andar.&#10;3. Mande imprimir de novo.">{{.Edit.Text}}</textarea><small class="muted">Uma linha por passo. Endereços https viram links. Todos os computadores veem: nada de senha nem de dado de alguém.</small></div>
<p class="acoes"><button type="submit">Gravar</button></p></form></div>{{end}}
{{template "fim"}}`))
