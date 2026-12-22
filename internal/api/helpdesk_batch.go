package api

import (
	"cmp"
	"context"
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
)

// Uma resposta para vários pedidos (docs/pedir-ajuda.md): a pane que gerou vinte pedidos se responde e se
// resolve de uma vez, cada um com o seu histórico.

const maxBatch = 100

// batchActions: o que se faz com vários de uma vez. O resto depende de olhar cada um.
var batchActions = []struct{ ID, Label, Hint string }{
	{helpdesk.Reply, "Responder a todos", "os que ninguém assumiu ficam com você"},
	{helpdesk.Resolve, "Resolver todos", "encerra, com este texto como solução; cada pessoa tem 7 dias para dizer que não resolveu"},
	{helpdesk.Note, "Anotar em todos", "só a TI vê"},
	{helpdesk.Handover, "Passar todos para um colega", "o texto diz o que ele precisa saber; só a TI vê"},
}

type lotView struct {
	pageBase
	Rows     []helpRow
	Failed   []batchFailure
	Done     int
	Closed   int // dos escolhidos, os que já encerraram
	Text     string
	Action   string
	Actions  []struct{ ID, Label, Hint string }
	Canned   []batchCanned
	MaxText  int
	MaxBatch int
	People   []string // a quem dá para passar
	To       string
}

type batchCanned struct{ Title, Href string }

type batchFailure struct {
	ID        int64
	Href, Why string
}

// batchIDs: os números escolhidos, sem repetição.
func batchIDs(l []string) (ids []int64) {
	for _, s := range l {
		if n, err := strconv.ParseInt(s, 10, 64); err == nil && n > 0 && !slices.Contains(ids, n) {
			ids = append(ids, n)
		}
	}
	return ids[:min(len(ids), maxBatch)]
}

func batchHref(ids []int64) string {
	u := url.Values{}
	for _, id := range ids[:min(len(ids), maxBatch)] {
		u.Add("id", strconv.FormatInt(id, 10))
	}
	return "/painel/atendimento/lote?" + u.Encode()
}

// batchOpen: dos escolhidos, os que continuam abertos.
func (a *api) batchOpen(ctx context.Context, ids []int64) ([]helpdesk.Ticket, error) {
	open, err := a.store.HelpTickets(ctx, store.HelpFilter{Open: true, Limit: 1000})
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(open, func(t helpdesk.Ticket) bool { return !slices.Contains(ids, t.ID) }), nil
}

func (a *api) lotViewOf(r *http.Request, s panel.Session, ids []int64) (v lotView, err error) {
	ctx := r.Context()
	v = lotView{pageBase: a.baseFor(ctx, s, "Vários pedidos", "atendimento"), Action: helpdesk.Reply, Actions: batchActions, MaxText: protocol.MaxHelpNote, MaxBatch: maxBatch}
	open, err := a.batchOpen(ctx, ids)
	if err != nil {
		return v, err
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return v, err
	}
	if v.People, err = a.helpColleagues(ctx, s.Username); err != nil {
		return v, err
	}
	if len(v.People) == 0 {
		v.Actions = slices.DeleteFunc(slices.Clone(batchActions), func(b struct{ ID, Label, Hint string }) bool { return b.ID == helpdesk.Handover })
	} else if r.URL.Query().Get("acao") == helpdesk.Handover {
		v.Action = helpdesk.Handover
	}
	sortHelp(open, nil, a.now())
	for _, t := range open {
		v.Rows = append(v.Rows, a.helpRowOf(t, where))
	}
	v.Closed = len(ids) - len(open)
	canned, _, err := a.helpCanned(ctx)
	if err != nil {
		return v, err
	}
	pick, _ := strconv.ParseInt(r.URL.Query().Get("resposta"), 10, 64)
	for _, c := range canned {
		v.Canned = append(v.Canned, batchCanned{Title: c.Title, Href: batchHref(ids) + "&resposta=" + strconv.FormatInt(c.ID, 10)})
		if c.ID == pick {
			v.Text = c.Text // o {nome} fica: vira o de cada pessoa na hora de mandar
		}
	}
	return v, nil
}

// batchPage: GET /painel/atendimento/lote?id=1&id=2.
func (a *api) batchPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v, err := a.lotViewOf(r, s, batchIDs(r.URL.Query()["id"]))
	if err != nil {
		a.internalError(w, r, "ler os pedidos escolhidos", err)
		return
	}
	a.render(w, r, http.StatusOK, "pedidos-lote", v)
}

// batchAction: POST /painel/atendimento/lote (id..., acao, texto, para). O que falhar volta na página, com o
// motivo e o texto; o que deu certo está feito.
func (a *api) batchAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	ctx, action, text, ids := r.Context(), r.PostFormValue("acao"), protocol.CleanText(r.PostFormValue("texto")), batchIDs(r.PostForm["id"])
	why, to := "", ""
	if action == helpdesk.Handover {
		to = r.PostFormValue("para")
	}
	switch {
	case !slices.ContainsFunc(batchActions, func(b struct{ ID, Label, Hint string }) bool { return b.ID == action }):
		why = "escolha o que fazer"
	case len(ids) == 0:
		why = "nenhum pedido marcado"
	case action == helpdesk.Handover && to == "":
		why = "escolha para quem passar"
	default:
		if err := protocol.CheckSuggestionText(text, 2, protocol.MaxHelpNote, true); err != nil {
			why = "o texto: " + err.Error()
		}
	}
	var failed []batchFailure
	done := 0
	if why == "" {
		open, err := a.batchOpen(ctx, ids)
		if err != nil {
			a.internalError(w, r, "ler os pedidos escolhidos", err)
			return
		}
		people, err := a.helpColleagues(ctx, s.Username)
		if err != nil {
			a.internalError(w, r, "ler quem atende", err)
			return
		}
		for _, id := range ids {
			i := slices.IndexFunc(open, func(t helpdesk.Ticket) bool { return t.ID == id })
			refusal := "já estava encerrado"
			if i >= 0 {
				mine := helpdesk.Canned{Text: text}.Fill(cmp.Or(open[i].Person, open[i].Account))
				var t helpdesk.Ticket
				if action == helpdesk.Handover {
					mine = text
					t, refusal, err = a.helpPass(ctx, id, s.Username, to, text, people)
				} else {
					t, refusal, err = a.helpAct(ctx, id, action, s.Username, mine)
				}
				if err != nil {
					a.logger.Error("vários pedidos de uma vez", "pedido", id, "error", err, "request_id", RequestID(ctx))
					refusal = "falha ao gravar; tente de novo"
				} else if refusal == "" {
					a.audit(r, s, "ajuda.atender", t.MachineID, helpAuditText(id, action, strings.TrimSpace(to+" "+mine)))
					done++
					continue
				}
			}
			failed = append(failed, batchFailure{ID: id, Href: fmt.Sprintf("/painel/atendimento/%d", id), Why: refusal})
		}
		if done > 0 {
			a.tgKickResults()
		}
		if len(failed) == 0 {
			http.Redirect(w, r, "/painel/atendimento?lote="+strconv.Itoa(done), http.StatusSeeOther)
			return
		}
		ids = nil
		for _, f := range failed {
			ids = append(ids, f.ID)
		}
	}
	v, err := a.lotViewOf(r, s, ids)
	if err != nil {
		a.internalError(w, r, "ler os pedidos escolhidos", err)
		return
	}
	v.Text, v.Failed, v.Done, v.Action, v.To = text, failed, done, action, to
	if why != "" {
		v.Error = "Nada foi feito: " + why + "."
	}
	a.render(w, r, http.StatusUnprocessableEntity, "pedidos-lote", v)
}

func init() {
	template.Must(pages.New("pedidos-lote").Parse(`{{template "topo" .}}
<h1>Vários pedidos de uma vez</h1>
{{if .Failed}}<p class="aviso erro" role="alert">{{if .Done}}Feito em {{.Done}}. {{end}}Ficaram de fora: {{range $i, $f := .Failed}}{{if $i}}; {{end}}<a href="{{$f.Href}}">nº {{$f.ID}}</a> ({{$f.Why}}){{end}}.</p>{{end}}
{{if .Rows}}{{if and .Closed (not .Failed)}}<p class="muted">{{.Closed}} dos escolhidos já encerraram e ficam de fora.</p>{{end}}
<form class="formulario" method="post" action="/painel/atendimento/lote"><div class="card"><div class="card-cab"><h2>{{len .Rows}} pedido(s)</h2><span class="muted">desmarque o que for outro caso</span></div>
<div class="tabela"><table><thead><tr><th></th><th>Pedido</th><th>Quem</th><th>O que está acontecendo</th><th>Situação</th></tr></thead><tbody>
{{range .Rows}}<tr><td><input type="checkbox" name="id" value="{{.ID}}" checked aria-label="pedido nº {{.ID}}"></td><td class="nowrap"><a href="{{.Href}}">nº {{.ID}}</a></td><td>{{.Person}}<br><small class="muted">{{.Machine}}{{if .Place}} · {{.Place}}{{end}}</small></td><td><b>{{.Category}}</b><br>{{.Text}}</td><td><span class="job {{.Class}}">{{.StateLabel}}</span>{{if .Assigned}}<br><small class="muted">com {{.Assigned}}</small>{{end}}</td></tr>{{end}}</tbody></table></div></div>
<div class="card"><div class="card-cab"><h2>O que fazer</h2></div><div class="campo"><label for="lote-texto">Texto</label><textarea id="lote-texto" name="texto" rows="4" minlength="2" maxlength="{{.MaxText}}" required autofocus placeholder="{{if eq .Action "passar"}}Saio de férias hoje. Os três dependem da peça que chega na segunda.{{else}}Olá, {nome}. O servidor de impressão voltou. Pode tentar de novo.{{end}}">{{.Text}}</textarea><small class="muted"><code>{nome}</code> vira o primeiro nome de cada pessoa.</small></div>
{{if .Canned}}<p class="prontas"><span class="muted">Respostas prontas:</span> {{range .Canned}}<a class="pronta" href="{{.Href}}">{{.Title}}</a> {{end}}</p>{{end}}
<fieldset class="escolhas"><legend>Com todos os marcados</legend>{{range .Actions}}<label class="opcao"><input type="radio" name="acao" value="{{.ID}}" required{{if eq .ID $.Action}} checked{{end}}><span><b>{{.Label}}</b><small>{{.Hint}}</small></span></label>{{end}}</fieldset>
{{if .People}}<div class="campo"><label for="lote-para">Para passar, a quem</label><select id="lote-para" name="para"><option value="">escolha</option>{{range .People}}<option{{if eq . $.To}} selected{{end}}>{{.}}</option>{{end}}</select></div>{{end}}
<p class="acoes"><button type="submit">Fazer</button> <a class="btn sec" href="/painel/atendimento">Voltar à fila</a></p></div></form>
{{else}}<p class="vazio"><strong>Nenhum pedido aberto entre os escolhidos</strong><a href="/painel/atendimento">Voltar à fila</a> e marcar os pedidos.</p>{{end}}
{{template "fim" .}}`))
}
