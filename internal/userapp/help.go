package userapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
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

type helpDraft struct {
	Category, Text, Contact string
	Reply                   int64    // o texto é a resposta deste pedido, não um pedido novo
	Answers                 []string // as respostas às perguntas do assunto
}

type helpOption struct {
	ID, Label string
	Selected  bool
	Asks      []helpAsk
}

// helpAsk: uma pergunta do assunto, no formulário.
type helpAsk struct{ Field, Ask, Value string }

// helpAskField: o campo da resposta. O assunto vai no nome: ao trocar de assunto, a resposta do outro
// não acompanha.
func helpAskField(category string, i int) string { return "resp-" + category + "-" + strconv.Itoa(i) }

func helpAnswers(form url.Values, category string) []string {
	var out []string
	for i := range protocol.HelpAsks(category) {
		out = append(out, clip(strings.TrimSpace(form.Get(helpAskField(category, i))), protocol.MaxHelpAsk))
	}
	return out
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
	MaxAsk     int
	Fixes      []protocol.SelfServiceFixOption // o que dá para tentar antes de pedir
	Fixing     *helpFixing                     // a última tentativa
	Guides     string                          // o endereço da aba Como fazer; vazio: não há guias
	Photo      *photoView                      // a foto da tela em preparo
}

// helpFixing: a correção que a pessoa pediu, em palavras.
type helpFixing struct {
	Text, Class string
	Running     bool
}

func helpFixingOf(f *protocol.SelfServiceFixing) *helpFixing {
	if f == nil {
		return nil
	}
	switch f.State {
	case protocol.SelfFixDone:
		return &helpFixing{Text: f.Text + " Não resolveu? Peça ajuda aqui embaixo.", Class: "sucesso"}
	case protocol.SelfFixFailed:
		return &helpFixing{Text: f.Text, Class: "atencao"}
	}
	return &helpFixing{Text: "O computador está cuidando disto: " + f.Label + ".", Class: "andamento", Running: true}
}

type helpItem struct {
	ID                         int64
	Category, Text, When       string
	Label, Class, By, Response string
	Open                       bool
	Talk                       []helpLine
	CanReply                   bool
	Draft                      string // a resposta que não foi aceita
	MaxText                    int
	Subject                    string      // o assunto, como o servidor o chama
	Waiting                    bool        // ninguém da TI pegou ainda
	Maybe                      []guideLink // guias que combinam com o pedido que ninguém pegou ainda
	CanPhoto, CanShoot         bool        // mandar foto da tela; fotografar daqui (Windows)
	CanRate                    bool        // dizer o que achou do atendimento
}

type helpLine struct {
	By, When, Text string // By vazio: a própria pessoa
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
	p := &helpPage{Note: st.Note, MaxText: protocol.MaxHelpText, MaxContact: protocol.MaxHelpContact, MaxAsk: protocol.MaxHelpAsk, Fixes: st.Fixes, Fixing: helpFixingOf(st.Fixing)}
	for _, t := range st.Tickets {
		it := helpItem{ID: t.ID, Category: protocol.HelpCategoryLabel(t.Category), Text: t.Text, When: t.CreatedAt.In(a.loc()).Format("02/01 15:04"), Response: t.Reply,
			Open: protocol.HelpOpen(t.State), CanReply: t.CanReply, MaxText: protocol.MaxHelpText, CanPhoto: t.CanPhoto, CanRate: t.CanRate, CanShoot: a.Capture != nil,
			Subject: t.Category, Waiting: t.State == protocol.HelpNew}
		for _, l := range t.Talk {
			it.Talk = append(it.Talk, helpLine{By: l.By, When: l.At.In(a.loc()).Format("02/01 15:04"), Text: l.Text})
		}
		if draft != nil && draft.Reply == t.ID {
			it.Draft = draft.Text
		}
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
		o := helpOption{ID: c.ID, Label: c.Label, Selected: draft != nil && draft.Reply == 0 && draft.Category == c.ID}
		for i, q := range protocol.HelpAsks(c.ID) {
			k := helpAsk{Field: helpAskField(c.ID, i), Ask: q.Ask}
			if o.Selected && i < len(draft.Answers) {
				k.Value = draft.Answers[i]
			}
			o.Asks = append(o.Asks, k)
		}
		p.Options = append(p.Options, o)
	}
	if draft != nil && draft.Reply == 0 {
		p.Text, p.Contact = draft.Text, draft.Contact
	}
	return p
}

// helpAlert: há resposta da TI num pedido aberto (o "!" no menu).
func helpAlert(st *protocol.SelfServiceHelpState) bool {
	for _, t := range st.Tickets {
		mine := len(t.Talk) > 0 && t.Talk[len(t.Talk)-1].By == "" // já respondi: a vez é da TI
		if t.State == protocol.HelpAttending && t.Reply != "" && !mine {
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

// help: POST ajuda (o pedido novo), ajuda-responder (a mensagem no pedido) e ajuda-encerrar ("já
// resolveu").
func (a *App) help(w http.ResponseWriter, r *http.Request, sub string) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	h := protocol.SelfServiceHelp{Category: r.PostForm.Get("assunto"), Text: r.PostForm.Get("texto"), Contact: r.PostForm.Get("contato")}
	h.Clean()
	answers := helpAnswers(r.PostForm, h.Category)
	var id int64
	if sub != "ajuda" {
		var err error
		if id, err = strconv.ParseInt(r.PostForm.Get("id"), 10, 64); err != nil || id <= 0 {
			http.Error(w, "pedido inválido", http.StatusBadRequest)
			return
		}
	}
	back := func(f flash, ok bool) {
		a.mu.Lock()
		a.flash, a.helpDraft = &f, nil
		if !ok && sub != "ajuda-encerrar" && sub != "ajuda-avaliar" {
			a.helpDraft = &helpDraft{Reply: id, Category: h.Category, Text: clip(h.Text, protocol.MaxHelpText), Contact: clip(h.Contact, protocol.MaxHelpContact), Answers: answers}
		}
		a.mu.Unlock()
		http.Redirect(w, r, a.base()+"?aba="+tabHelp, http.StatusSeeOther)
	}
	req := localapi.Request{Op: localapi.OpHelp, Name: h.Category, Detail: h.Text, Contact: h.Contact}
	want := protocol.SelfServiceHelpOpened
	switch sub {
	case "ajuda-encerrar":
		req, want = localapi.Request{Op: localapi.OpHelpClose, ID: id}, protocol.SelfServiceHelpCancelled
	case "ajuda-avaliar":
		req, want = localapi.Request{Op: localapi.OpHelpClose, ID: id, Name: r.PostForm.Get("nota"), Detail: h.Text}, protocol.SelfServiceHelpRated
	case "ajuda-responder":
		if protocol.CheckSuggestionText(h.Text, protocol.MinHelpAnswer, protocol.MaxHelpText, true) != nil {
			back(flash{"erro", "Escreva a mensagem (de 2 a 1000 letras)."}, false)
			return
		}
		req, want = localapi.Request{Op: localapi.OpHelpReply, ID: id, Detail: h.Text}, protocol.SelfServiceHelpAnswered
	default:
		if protocol.CheckSuggestionText(h.Text, protocol.MinHelpText, protocol.MaxHelpText, true) != nil {
			back(flash{"erro", "Conte o que está acontecendo (de 5 a 1000 letras)."}, false)
			return
		}
		req.Detail = protocol.WithHelpAnswers(h.Category, h.Text, answers)
		if protocol.CheckSuggestionText(req.Detail, protocol.MinHelpText, protocol.MaxHelpText, true) != nil {
			back(flash{"erro", "Com as respostas, o texto passou de 1000 letras. Encurte um pouco."}, false)
			return
		}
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

const (
	fixEvery = 3 * time.Second
	fixWait  = 45 * time.Second
)

// helpFix: POST ajuda-corrigir (correcao). A página espera o computador terminar (costuma levar
// segundos) e volta com o resultado; passou do prazo, a aba diz que ele ainda está trabalhando.
func (a *App) helpFix(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	back := func(f *flash) {
		a.mu.Lock()
		a.flash = f
		a.mu.Unlock()
		http.Redirect(w, r, a.base()+"?aba="+tabHelp, http.StatusSeeOther)
	}
	if f := a.askFix(r.Context(), r.PostForm.Get("correcao")); f.fix == nil {
		kind := "atencao"
		if !f.refused {
			kind = "erro"
		}
		back(&flash{kind, f.text})
		return
	}
	back(nil) // a aba mostra o resultado, ou que ainda está em andamento
}

const helpTmpl = `{{define "ajuda"}}{{with .Help}}<div class="atendimento">
<div class="central-titulo"><span aria-hidden="true">{{template "icone" "ajuda"}}</span><h1>Atendimento da TI</h1></div>
{{if .Note}}<p class="aviso andamento help-aviso">{{.Note}}</p>{{end}}
{{if or .Open .Past .Fixes}}<nav class="atalhos-ti" aria-label="Atendimento da TI">
{{if not .Full}}<a href="#pedir">Novo pedido</a>{{end}}
{{if .Open}}<a href="#abertos">Em aberto ({{len .Open}})</a>{{end}}
{{if .Fixes}}<a href="#tentar">Correções rápidas</a>{{end}}
{{if .Past}}<a href="#anteriores">Pedidos anteriores ({{len .Past}})</a>{{end}}
</nav>{{end}}
{{template "ajuda-foto" .}}{{if .Open}}<section id="abertos"><h2>Seus pedidos abertos</h2><ul class="lista">{{range .Open}}{{template "ajuda-item" .}}{{end}}</ul></section>{{end}}
{{if .Fixes}}<section id="tentar"><h2>Tente resolver agora</h2>
{{with .Fixing}}<p class="aviso {{.Class}}" role="status">{{.Text}}{{if .Running}} <a href="{{$.Base}}?aba=ajuda">Ver se terminou</a>{{end}}</p>{{end}}
<p class="nota">O computador faz sozinho, em menos de um minuto. Você pode continuar trabalhando.</p>
<ul class="lista">{{range .Fixes}}<li><div><strong>{{.Label}}</strong><span class="det">{{.Hint}}</span></div><form method="post" action="{{$.Base}}ajuda-corrigir"><input type="hidden" name="correcao" value="{{.ID}}"><button class="sec" type="submit" aria-label="Tentar resolver: {{.Label}}">Tentar</button></form></li>{{end}}</ul></section>{{end}}
<section class="sugerir" id="pedir"><h2>{{if .Open}}Pedir ajuda com outra coisa{{else}}Pedir ajuda à equipe de TI{{end}}</h2>
{{if .Full}}<p class="vazio">Você já tem pedidos abertos demais. Espere a resposta da equipe de TI, ou encerre um deles.</p>
{{else}}{{if .Guides}}<p class="nota">Antes, vale olhar os guias em <a href="{{.Guides}}">Como fazer</a>.</p>{{end}}<p class="nota">A equipe recebe os dados do computador junto com o pedido.</p>
<form method="post" action="{{$.Base}}ajuda"><label for="aj-assunto">Sobre o que é</label><select id="aj-assunto" name="assunto" required><option value="">escolha</option>{{range .Options}}<option value="{{.ID}}"{{if .Selected}} selected{{end}}>{{.Label}}</option>{{end}}</select>
{{range .Options}}{{if .Asks}}<div class="perg perg-{{.ID}}">{{range .Asks}}<label for="{{.Field}}">{{.Ask}} <span class="opc">(se souber)</span></label><input id="{{.Field}}" type="text" name="{{.Field}}" value="{{.Value}}" maxlength="{{$.Help.MaxAsk}}" autocomplete="off">{{end}}</div>{{end}}{{end}}
<label for="aj-texto">O que está acontecendo</label><textarea id="aj-texto" aria-describedby="aviso-senha" name="texto" rows="5" minlength="5" maxlength="{{.MaxText}}" required placeholder="Ex.: a impressora do corredor mostra um erro na fila desde hoje cedo.">{{.Text}}</textarea>
<label for="aj-contato">Como falar com você <span class="opc">(opcional)</span></label><input id="aj-contato" type="text" name="contato" value="{{.Contact}}" maxlength="{{.MaxContact}}" autocomplete="off" placeholder="Ex.: ramal 1234, até as 17h">
<p class="nota" id="aviso-senha">Nunca escreva sua senha aqui. A equipe de TI não pede senha.</p>
<button type="submit">Enviar à TI</button></form>{{end}}</section>
{{if .Past}}<section id="anteriores"><h2>Pedidos anteriores</h2><ul class="lista">{{range .Past}}{{template "ajuda-item" .}}{{end}}</ul></section>{{end}}</div>{{end}}{{end}}
{{define "ajuda-foto"}}{{with .Photo}}<section id="foto" class="foto-pronta">{{if .Wait}}<h2>Abra a janela com o problema</h2><p class="aviso andamento" role="status">A foto da tela sai em instantes. Esta página volta sozinha com ela, e nada é mandado antes de você conferir.</p>
{{else if .Error}}<p class="aviso erro" role="status">{{.Error}}</p>
{{else}}<h2>Confira a foto antes de mandar</h2><p class="nota">Pedido nº {{.ID}}. Se aparece algo que a TI não precisa ver, como uma senha ou um documento, não mande: tire outra.</p><img src="{{.Src}}" alt="A foto que será mandada">
<form method="post" action="ajuda-foto" class="foto-acoes"><input type="hidden" name="id" value="{{.ID}}"><button type="submit" name="acao" value="enviar">Mandar à TI</button>{{if .CanShoot}}<button class="sec" type="submit" name="acao" value="tela">Tirar outra em 8 segundos</button>{{end}}<button class="sec" type="submit" name="acao" value="descartar">Não mandar</button></form>{{end}}</section>{{end}}{{end}}
{{define "ajuda-item"}}<li class="ajuda"><div><strong>{{.Category}}</strong><span class="ver">pedido nº {{.ID}} · {{.When}}{{if .By}} · com {{.By}}{{end}}</span><span class="det">{{.Text}}</span>{{if .Talk}}<ul class="conversa">{{range .Talk}}<li{{if .By}} class="ti"{{end}}><small class="nota">{{if .By}}{{.By}}, da TI{{else}}Você{{end}} · {{.When}}</small>{{.Text}}</li>{{end}}</ul>{{else if .Response}}<span class="resposta">Resposta da TI: {{.Response}}</span>{{end}}
{{if .CanReply}}<details class="responder"{{if .Draft}} open{{end}}><summary>{{if .Open}}Responder à TI{{else}}Não resolveu? Conte o que falta{{end}}</summary><form method="post" action="ajuda-responder"><input type="hidden" name="id" value="{{.ID}}"><textarea aria-label="Mensagem sobre o pedido {{.ID}}" name="texto" rows="3" minlength="2" maxlength="{{.MaxText}}" required>{{.Draft}}</textarea><button type="submit">Enviar</button></form></details>{{end}}
{{if .Maybe}}<div class="talvez">Enquanto a TI não responde, talvez ajude: {{range $i, $g := .Maybe}}{{if $i}} · {{end}}<a href="{{$g.Href}}">{{$g.Title}}</a>{{end}}</div>{{end}}
{{if .CanPhoto}}<details class="responder"><summary>Mostrar a tela à TI</summary>{{if .CanShoot}}<form method="post" action="ajuda-foto"><input type="hidden" name="id" value="{{.ID}}"><p class="nota">Clique e abra a janela com o problema: a foto sai em 8 segundos, da tela em que estiver o mouse. Você confere antes de mandar.</p><button type="submit" name="acao" value="tela">Fotografar a tela em 8 segundos</button></form>{{end}}
<form method="post" action="ajuda-foto" enctype="multipart/form-data"><input type="hidden" name="id" value="{{.ID}}"><label>{{if .CanShoot}}Ou escolha{{else}}Escolha{{end}} uma imagem do computador (PNG ou JPEG)<input type="file" name="arquivo" accept="image/png,image/jpeg" required></label><button class="sec" type="submit" name="acao" value="arquivo">Usar esta imagem</button></form></details>{{end}}
{{if .Open}}<form method="post" action="ajuda-encerrar"><input type="hidden" name="id" value="{{.ID}}"><button class="sec" type="submit">Já resolveu, pode encerrar</button></form>{{end}}
{{if .CanRate}}<form method="post" action="ajuda-avaliar" class="avaliar"><input type="hidden" name="id" value="{{.ID}}"><p><b>Como foi o atendimento?</b></p><input type="text" name="texto" maxlength="{{.MaxText}}" placeholder="quer dizer algo? (opcional)" aria-label="comentário sobre o atendimento"><p><button type="submit" name="nota" value="bom">👍 Bom</button> <button class="sec" type="submit" name="nota" value="ruim">👎 Podia ser melhor</button></p></form>{{end}}</div><span class="selo {{.Class}}">{{.Label}}</span></li>{{end}}`

const supportCSS = `
.atendimento .lista .ajuda .det{font-size:.95rem;color:var(--texto);margin:.65rem 0 .3rem}
.atendimento .lista .conversa{display:grid;gap:.5rem}
.atendimento .lista .conversa li{justify-self:end;width:fit-content;max-width:92%;padding:.7rem 1rem;margin:0;line-height:1.5;border:1px solid var(--borda);border-radius:12px 12px 3px;background:#f7f9fc}
.atendimento .lista .conversa li.ti{justify-self:start;border-color:#c7dbfc;background:#eef5ff;border-radius:12px 12px 12px 3px}
.atendimento .conversa li.ti small,.atendimento .responder summary{color:var(--azul);font-weight:600}
.atendimento .responder summary{padding-block:.3rem}
.atendimento .responder{margin:.25rem 0}
.atendimento .lista .ajuda .talvez{display:block}
.atendimento .avaliar button{margin-bottom:.4rem}
.atendimento #aviso-senha{margin-top:.55rem}
.atendimento #pedir form{max-width:46rem}
pre.copiar{padding:1rem;border-radius:10px;line-height:1.65}
.central-guias .guias{margin:1rem 0 0}
.central-guias .guias>li{padding:0}
.central-guias summary{display:flex;align-items:center;gap:.75rem;list-style:none;padding:1rem .3rem;overflow-wrap:anywhere}
.central-guias summary::-webkit-details-marker{display:none}
.central-guias summary .ver{margin-left:auto;font-size:.8rem;font-weight:500}
.central-guias summary .ic{width:1.1rem;height:1.1rem;flex:none;color:var(--azul)}
.central-guias summary:hover,.central-guias details[open] summary{color:var(--azul)}
.central-guias details[open] .ic{transform:rotate(180deg)}
.central-guias .guias .passos{margin:.1rem .3rem .75rem;max-width:78ch;line-height:1.7}
.central-guias details form,.central-guias details>.nota{margin:.7rem .3rem 1.2rem}
.central-guias details form .nota{margin:0 .4rem 0 0}
.sistemas-ti{display:grid;grid-template-columns:repeat(auto-fit,minmax(min(100%,22rem),1fr));gap:.7rem;list-style:none;padding:0}
.sistemas-ti li{display:flex;flex-wrap:wrap;justify-content:space-between;gap:.4rem 1rem;align-items:center;padding:.95rem 1rem;border-radius:12px;border:1px solid var(--borda);overflow-wrap:anywhere}
.sistemas-ti .det{flex-basis:100%;font-size:.86rem}
.sistemas-ti .selo{display:inline-flex;align-items:center;gap:.35rem}
.sistemas-ti .selo:before{content:"";border-radius:50%;width:.4rem;height:.4rem;background:currentColor}
@media(max-width:550px){
.central-guias summary{display:grid;grid-template-columns:1fr auto;gap:.3rem .6rem}
.central-guias summary .ver{grid-row:2;margin-left:0}
.central-guias summary .ic{grid-row:1 / 3;grid-column:2}
.atalhos-ti a{flex-grow:1;justify-content:center}
}
`
