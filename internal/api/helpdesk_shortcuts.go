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
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// Os atalhos do pedido de ajuda (docs/pedir-ajuda.md): o roteiro do assunto com as correções que
// costumam resolver, e as respostas prontas. Tudo na página do pedido, para quem atende não
// precisar sair dela.

const maxCannedTitle = 60

type helpGuideView struct {
	Steps []string
	Fixes []jobs.QuickFix
	Fix   quickFixView // o que está em andamento, ou o último resultado
}

// helpGuide monta o roteiro do pedido aberto. fixes: quem olha pode pedir as correções.
func (a *api) helpGuide(ctx context.Context, t helpdesk.Ticket, fixes bool) (v helpGuideView, waiting bool, err error) {
	p, ok := helpdesk.PlaybookFor(t.Category)
	if ok {
		v.Steps = p.Steps
	}
	if !fixes || t.MachineID == "" {
		return v, false, nil
	}
	js, err := a.store.Jobs(ctx, t.MachineID, openJobsScan)
	if err != nil {
		return v, false, err
	}
	if v.Fix, waiting, err = a.quickFixView(ctx, t.MachineID, true, false, js); err != nil || v.Fix.Waiting != "" {
		return v, waiting, err
	}
	for _, id := range p.Fixes {
		if i := slices.IndexFunc(v.Fix.List, func(q jobs.QuickFix) bool { return q.ID == id }); i >= 0 {
			v.Fixes = append(v.Fixes, v.Fix.List[i])
		}
	}
	return v, waiting, nil
}

// helpFixDone volta ao pedido depois da correção pedida por lá, e deixa a nota para a equipe: quem
// receber o caso sabe o que já foi tentado.
func (a *api) helpFixDone(r *http.Request, s panel.Session, ticket int64, machineID, fix string, job int64) (back string, ok bool) {
	t, _, found, err := a.store.HelpTicket(r.Context(), ticket)
	if err != nil || !found || t.MachineID != machineID {
		return "", false
	}
	if job > 0 && protocol.HelpOpen(t.State) {
		text := fmt.Sprintf("Correção rápida: %s (job %d).", quickFixLabel(fix), job)
		if _, refusal, err := a.helpAct(r.Context(), ticket, helpdesk.Note, s.Username, text); err != nil || refusal != "" {
			a.logger.Warn("pedido de ajuda: a nota da correção não foi gravada", "pedido", ticket, "error", err, "motivo", refusal)
		}
	}
	return fmt.Sprintf("/painel/atendimento/%d", ticket), true
}

// helpCanned: as respostas prontas da instituição; sem nenhuma, as que vêm com o patchd.
func (a *api) helpCanned(ctx context.Context) (list []helpdesk.Canned, own bool, err error) {
	list, err = a.store.HelpCanned(ctx)
	if err != nil {
		return nil, false, err
	}
	if len(list) == 0 {
		return helpdesk.DefaultCanned, false, nil
	}
	return list, true, nil
}

type cannedView struct {
	pageBase
	List            []helpdesk.Canned
	Own             bool
	Title, Text     string
	MaxTitle, MaxTx int
}

// helpCannedPage: GET /painel/atendimento/respostas.
func (a *api) helpCannedPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := cannedView{pageBase: a.base(r, "Respostas prontas", "atendimento"), MaxTitle: maxCannedTitle, MaxTx: protocol.MaxHelpNote, Title: q.Get("titulo"), Text: q.Get("texto")}
	var err error
	if v.List, v.Own, err = a.helpCanned(r.Context()); err != nil {
		a.internalError(w, r, "ler as respostas prontas", err)
		return
	}
	switch {
	case q.Get("erro") != "":
		v.Error = "Nada foi gravado: " + shortError(q.Get("erro"), 200) + "."
	case q.Get("feito") != "":
		v.Flash = "Feito."
	}
	a.render(w, r, http.StatusOK, "respostas-prontas", v)
}

// helpCannedAddAction: POST /painel/atendimento/respostas/incluir (titulo, texto).
func (a *api) helpCannedAddAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	c := helpdesk.Canned{Title: strings.Join(strings.Fields(r.PostFormValue("titulo")), " "), Text: protocol.CleanText(r.PostFormValue("texto"))}
	refusal := ""
	if n := utf8.RuneCountInString(c.Title); n < 2 || n > maxCannedTitle {
		refusal = fmt.Sprintf("o título tem de 2 a %d caracteres", maxCannedTitle)
	} else if err := protocol.CheckSuggestionText(c.Text, 5, protocol.MaxHelpNote, true); err != nil {
		refusal = "o texto: " + err.Error()
	}
	if refusal == "" {
		switch _, err := a.store.AddHelpCanned(r.Context(), c, s.Username, a.now()); {
		case errors.Is(err, store.ErrCannedExists):
			refusal = err.Error()
		case err != nil:
			a.internalError(w, r, "gravar a resposta pronta", err)
			return
		}
	}
	if refusal != "" {
		http.Redirect(w, r, "/painel/atendimento/respostas?"+url.Values{"erro": {refusal}, "titulo": {c.Title}, "texto": {c.Text}}.Encode(), http.StatusSeeOther)
		return
	}
	a.audit(r, s, "ajuda.resposta_pronta", c.Title, "incluída")
	http.Redirect(w, r, "/painel/atendimento/respostas?feito=1", http.StatusSeeOther)
}

// helpCannedDeleteAction: POST /painel/atendimento/respostas/{id}/apagar.
func (a *api) helpCannedDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	list, err := a.store.HelpCanned(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as respostas prontas", err)
		return
	}
	i := slices.IndexFunc(list, func(c helpdesk.Canned) bool { return c.ID == id })
	if i >= 0 {
		if _, err := a.store.DeleteHelpCanned(r.Context(), id); err != nil {
			a.internalError(w, r, "apagar a resposta pronta", err)
			return
		}
		a.audit(r, s, "ajuda.resposta_pronta", list[i].Title, "apagada")
	}
	http.Redirect(w, r, "/painel/atendimento/respostas?feito=1", http.StatusSeeOther)
}

var _ = template.Must(pages.New("respostas-prontas").Parse(`{{template "topo" .}}
<h1>Respostas prontas</h1>
<p class="muted">Aparecem na página do pedido: um toque põe o texto na caixa, para ajustar antes de mandar. <code>{nome}</code> vira o primeiro nome da pessoa. <a href="/painel/atendimento">Pedidos de ajuda</a></p>
{{if not .Own}}<p class="aviso ok">Estas vêm com o patchd. Ao gravar a primeira da sua equipe, elas saem e ficam só as suas.</p>{{end}}
<div class="card"><div class="tabela"><table><thead><tr><th>Título</th><th>Texto</th>{{if and .Admin .Own}}<th></th>{{end}}</tr></thead><tbody>
{{range .List}}<tr><td><b>{{.Title}}</b></td><td class="col-texto"><span class="help-texto">{{.Text}}</span></td>{{if and $.Admin $.Own}}<td><form method="post" action="/painel/atendimento/respostas/{{.ID}}/apagar"><button class="perigo" type="submit">Apagar</button></form></td>{{end}}</tr>{{end}}</tbody></table></div></div>
{{if .Admin}}<div class="card"><div class="card-cab"><h2>Nova resposta</h2></div><form class="formulario" method="post" action="/painel/atendimento/respostas/incluir">
<div class="campo"><label for="rp-titulo">Título</label><input id="rp-titulo" name="titulo" minlength="2" maxlength="{{.MaxTitle}}" value="{{.Title}}" required placeholder="Ex.: Senha vencida"></div>
<div class="campo"><label for="rp-texto">Texto</label><textarea id="rp-texto" name="texto" rows="4" minlength="5" maxlength="{{.MaxTx}}" required placeholder="Ex.: Olá, {nome}. A sua senha venceu. Troque em https://senha.exemplo.local e entre de novo.">{{.Text}}</textarea></div>
<p class="acoes"><button type="submit">Gravar</button></p></form></div>{{end}}
{{template "fim"}}`))
