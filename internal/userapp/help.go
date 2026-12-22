package userapp

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/ui"
)

// Pedir ajuda (docs/pedir-ajuda.md): quem usa o computador diz o que está acontecendo, e a
// equipe de TI recebe o pedido com o computador já identificado. A aba só existe se o servidor
// recebe pedidos.

const tabHelp = "ajuda"

// IcAjuda: a interrogação no balão.
var IcAjuda = ui.Icon(`<path d="M21 12a8 8 0 0 1-8 8H4l2.3-2.9A8 8 0 1 1 21 12Z"/><path d="M10.6 9.4a2.4 2.4 0 1 1 3.4 2.2c-.7.4-1 .8-1 1.5"/><path d="M13 15.8v.01"/>`)

type helpDraft struct{ Category, Text, Contact string }

type helpOption struct {
	ID, Label string
	Selected  bool
}

// helpPage: a aba.
type helpPage struct {
	Note       string
	Open, Past []helpItem
	Options    []helpOption
	Text       string // o rascunho que não foi aceito
	Contact    string
	Full       bool // já tem pedidos abertos demais
	MaxText    int
	MaxContact int
}

type helpItem struct {
	ID                         int64
	Category, Text, When       string
	Label, Class, By, Response string
	Open                       bool
}

func helpLabel(v protocol.SelfServiceHelpView) (label, class string) {
	switch v.State {
	case protocol.HelpNew:
		return "Esperando a TI", "neutro"
	case protocol.HelpAttending:
		return "Em atendimento", "andamento"
	case protocol.HelpDone:
		return "Resolvido", "sucesso"
	case protocol.HelpCancelled:
		return "Encerrado por você", "neutro"
	}
	return v.State, "neutro"
}

func (a *App) helpView(st *protocol.SelfServiceHelpState, draft *helpDraft) *helpPage {
	p := &helpPage{Note: st.Note, MaxText: protocol.MaxHelpText, MaxContact: protocol.MaxHelpContact}
	for _, t := range st.Tickets {
		it := helpItem{ID: t.ID, Category: protocol.HelpCategoryLabel(t.Category), Text: t.Text, When: t.CreatedAt.In(a.loc()).Format("02/01 15:04"), Response: t.Reply,
			Open: protocol.HelpOpen(t.State)}
		it.Label, it.Class = helpLabel(t)
		if it.Open {
			it.By = t.By
			p.Open = append(p.Open, it)
		} else {
			p.Past = append(p.Past, it)
		}
	}
	p.Full = len(p.Open) >= protocol.MaxOpenHelp
	for _, c := range protocol.HelpCategories {
		p.Options = append(p.Options, helpOption{ID: c.ID, Label: c.Label, Selected: draft != nil && draft.Category == c.ID})
	}
	if draft != nil {
		p.Text, p.Contact = draft.Text, draft.Contact
	}
	return p
}

// helpAlert: há resposta da TI num pedido aberto (o "!" no menu).
func helpAlert(st *protocol.SelfServiceHelpState) bool {
	for _, t := range st.Tickets {
		if t.State == protocol.HelpAttending && t.Reply != "" {
			return true
		}
	}
	return false
}

// helpKey: o que mudou e merece aviso no ícone.
func helpKey(t protocol.SelfServiceHelpView) string { return t.State + "\x00" + t.Reply }

// helpNotice: o balão. Vazio: nada a dizer.
func helpNotice(t protocol.SelfServiceHelpView, before string) string {
	what := fmt.Sprintf("Pedido de ajuda nº %d", t.ID)
	reply := clip(strings.Join(strings.Fields(t.Reply), " "), 120)
	state, said, _ := strings.Cut(before, "\x00")
	switch {
	case t.State == protocol.HelpDone && state != protocol.HelpDone:
		if reply != "" {
			return what + " resolvido: " + reply
		}
		return what + " resolvido"
	case t.State == protocol.HelpCancelled:
		return ""
	case t.Reply != said && reply != "":
		return what + ", resposta da TI: " + reply
	case t.State == protocol.HelpAttending && state == protocol.HelpNew:
		if t.By != "" {
			return what + ": " + t.By + ", da TI, está atendendo"
		}
		return what + " em atendimento"
	}
	return ""
}

// help: POST ajuda (o pedido novo) e ajuda-encerrar ("já resolveu").
func (a *App) help(w http.ResponseWriter, r *http.Request, closing bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	h := protocol.SelfServiceHelp{Category: r.PostForm.Get("assunto"), Text: r.PostForm.Get("texto"), Contact: r.PostForm.Get("contato")}
	h.Clean()
	back := func(f flash, ok bool) {
		a.mu.Lock()
		a.flash, a.helpDraft = &f, nil
		if !ok && !closing {
			a.helpDraft = &helpDraft{Category: h.Category, Text: clip(h.Text, protocol.MaxHelpText), Contact: clip(h.Contact, protocol.MaxHelpContact)}
		}
		a.mu.Unlock()
		http.Redirect(w, r, a.base()+"?aba="+tabHelp, http.StatusSeeOther)
	}
	req := localapi.Request{Op: localapi.OpHelp, Name: h.Category, Detail: h.Text, Contact: h.Contact}
	want := protocol.SelfServiceHelpOpened
	if closing {
		id, err := strconv.ParseInt(r.PostForm.Get("id"), 10, 64)
		if err != nil || id <= 0 {
			http.Error(w, "pedido inválido", http.StatusBadRequest)
			return
		}
		req, want = localapi.Request{Op: localapi.OpHelpClose, ID: id}, protocol.SelfServiceHelpCancelled
	} else if err := protocol.CheckSuggestionText(h.Text, protocol.MinHelpText, protocol.MaxHelpText, true); err != nil {
		back(flash{"erro", "Conte o que está acontecendo (de 5 a 1000 letras)."}, false)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	resp, err := a.Call(ctx, req)
	switch {
	case err != nil:
		back(flash{"erro", "Não foi possível falar com o patchd neste computador: " + err.Error()}, false)
	case !resp.OK && (resp.Code == localapi.CodeInvalid || resp.Code == localapi.CodeServer):
		back(flash{"erro", sentence(resp.Error)}, false)
	case !resp.OK:
		back(flash{"erro", userError(resp)}, false)
	case resp.Result == nil || resp.Result.Status != want:
		msg := "O pedido não foi enviado."
		if resp.Result != nil && resp.Result.Message != "" {
			msg = resp.Result.Message
		}
		back(flash{"atencao", msg}, false)
	default:
		back(flash{"sucesso", resp.Result.Message}, true)
		a.kickWatch()
	}
}

const helpTmpl = `{{define "ajuda"}}{{with .Help}}
{{if .Note}}<p class="aviso andamento help-aviso">{{.Note}}</p>{{end}}
{{if .Open}}<section><h1>Seus pedidos abertos</h1><ul class="lista">{{range .Open}}{{template "ajuda-item" .}}{{end}}</ul></section>{{end}}
<section class="sugerir" id="pedir"><h1>{{if .Open}}Pedir ajuda com outra coisa{{else}}Pedir ajuda à equipe de TI{{end}}</h1>
{{if .Full}}<p class="vazio">Você já tem pedidos abertos demais. Espere a resposta da equipe de TI, ou encerre um deles.</p>
{{else}}<p class="nota">Não precisa dizer o nome do computador nem a versão de nada: a equipe já recebe isso junto.</p>
<form method="post" action="{{$.Base}}ajuda"><label for="aj-assunto">Sobre o que é</label><select id="aj-assunto" name="assunto" required><option value="">escolha</option>{{range .Options}}<option value="{{.ID}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
<label for="aj-texto">O que está acontecendo</label><textarea id="aj-texto" name="texto" rows="5" minlength="5" maxlength="{{.MaxText}}" required placeholder="Ex.: desde hoje cedo a impressora do corredor não imprime; aparece “erro” na fila">{{.Text}}</textarea>
<label for="aj-contato">Como falar com você <span class="opc">(opcional)</span></label><input id="aj-contato" type="text" name="contato" value="{{.Contact}}" maxlength="{{.MaxContact}}" autocomplete="off" placeholder="Ex.: ramal 1234, até as 17h">
<p class="nota">Nunca escreva sua senha aqui. A equipe de TI não pede senha.</p>
<button type="submit">Enviar à TI</button></form>{{end}}</section>
{{if .Past}}<section><h2>Pedidos anteriores</h2><ul class="lista">{{range .Past}}{{template "ajuda-item" .}}{{end}}</ul></section>{{end}}{{end}}{{end}}
{{define "ajuda-item"}}<li><div><strong>{{.Category}}</strong><span class="ver">pedido nº {{.ID}} · {{.When}}{{if .By}} · com {{.By}}{{end}}</span><span class="det">{{.Text}}</span>{{if .Response}}<span class="resposta">Resposta da TI: {{.Response}}</span>{{end}}
{{if .Open}}<form method="post" action="ajuda-encerrar"><input type="hidden" name="id" value="{{.ID}}"><button class="sec" type="submit">Já resolveu, pode encerrar</button></form>{{end}}</div><span class="selo {{.Class}}">{{.Label}}</span></li>{{end}}`
