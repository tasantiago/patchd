package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// O pedido por telefone (docs/pedir-ajuda.md): a pessoa liga, quem atende digita o nome dela, o computador
// aparece, e o pedido nasce com o diagnóstico e já com quem atendeu. Sem ele, metade do trabalho do N1
// não fica registrada, e o próximo a atender começa do zero. Só com os pedidos do patchd ligados.

const (
	maxCallers    = 20
	maxCallerName = 80
)

// callerRow: uma pessoa num computador. Conta vazia: o computador, sem ninguém conhecido.
type callerRow struct {
	Href, Person, Account, Machine, Place, Seen string
	MachineID                                   string
	On                                          bool
}

// findCallers procura pela pessoa e, depois, pelo computador (nome, IP, tombo, série).
func (a *api) findCallers(ctx context.Context, q string) (rows []callerRow, more bool, err error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, false, err
	}
	var on, off []callerRow // ligado agora vem antes: é dele que a pessoa costuma estar falando
	add := func(e equip, person, account string) {
		live, seen := a.presence(e)
		r := callerRow{Href: "/painel/atendimento/novo?" + url.Values{"maquina": {e.ID}, "conta": {account}}.Encode(), Person: person, Account: account, MachineID: e.ID,
			Machine: cmp.Or(e.Name, short(e.ID)), Place: e.localText(), Seen: seen, On: live}
		if live {
			on = append(on, r)
		} else {
			off = append(off, r)
		}
	}
	done := map[string]bool{}
	for _, e := range all {
		for _, u := range e.Users {
			if helpdesk.Matches(q, u.DisplayName, u.Account) {
				add(e, cmp.Or(u.DisplayName, u.Account), u.Account)
				done[e.ID] = true
			}
		}
	}
	for _, e := range filterEquip(all, equipQuery{Field: "todos", Q: q}) {
		if done[e.ID] {
			continue
		}
		for _, u := range e.Users {
			add(e, cmp.Or(u.DisplayName, u.Account), u.Account)
		}
		if len(e.Users) == 0 {
			add(e, "", "")
		}
	}
	rows = append(on, off...)
	return rows[:min(len(rows), maxCallers)], len(rows) > maxCallers, nil
}

type phoneForm struct{ Person, Contact, Category, Text, Fixed string }

// phoneAsks: as perguntas de um assunto (protocol.HelpAsks); a página mostra só as do escolhido.
type phoneAsks struct {
	ID   string
	Asks []protocol.HelpAsk
}

type phoneView struct {
	pageBase
	Q          string
	Searched   bool
	Rows       []callerRow
	More       bool
	Chosen     *callerRow
	MachineID  string
	Open       []helpRow // os abertos deste computador: talvez já seja o mesmo caso
	NoMachine  bool
	F          phoneForm
	Categories []struct{ ID, Label string }
	Asks       []phoneAsks // o que perguntar, conforme o assunto
	MaxText    int
	MaxNote    int
	MaxPerson  int
	MaxContact int
	CanDiag    bool
}

func (a *api) phoneBase(r *http.Request, s panel.Session) phoneView {
	v := phoneView{pageBase: a.baseFor(r.Context(), s, "Pedido por telefone", "atendimento"), Categories: protocol.HelpCategories, MaxText: protocol.MaxHelpText,
		MaxNote: protocol.MaxHelpNote, MaxPerson: maxCallerName, MaxContact: protocol.MaxHelpContact}
	for _, id := range protocol.HelpAskCategories() {
		v.Asks = append(v.Asks, phoneAsks{ID: id, Asks: protocol.HelpAsks(id)})
	}
	return v
}

// phoneChoose preenche o computador e a pessoa escolhidos. found falso: o computador não existe. A
// conta só vale se for de alguém daquele computador: é ela que vê o pedido na Central.
func (a *api) phoneChoose(ctx context.Context, v *phoneView, machine, account string) (found bool, err error) {
	where, err := a.equipByID(ctx)
	if err != nil {
		return false, err
	}
	e, ok := where[machine]
	if !ok {
		return false, nil
	}
	on, seen := a.presence(e)
	c := callerRow{Machine: cmp.Or(e.Name, short(e.ID)), Place: e.localText(), Seen: seen, On: on}
	for _, u := range e.Users {
		if account != "" && strings.EqualFold(u.Account, account) {
			c.Account, c.Person = u.Account, cmp.Or(u.DisplayName, u.Account)
		}
	}
	v.Chosen, v.MachineID, v.F.Person = &c, machine, cmp.Or(v.F.Person, c.Person)
	caps, err := a.canDiagnose(ctx, machine)
	if err != nil {
		return true, err
	}
	v.CanDiag = caps
	v.Open, err = a.machineHelp(ctx, machine)
	return true, err
}

func (a *api) canDiagnose(ctx context.Context, id string) (bool, error) {
	if a.jobKey == nil {
		return false, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	return slices.Contains(caps, protocol.CapabilityDiagnose), err
}

// phonePage: GET /painel/atendimento/novo (q; ou maquina e conta; ou sem=1).
func (a *api) phonePage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if a.noTickets(w, r) {
		return
	}
	q, v := r.URL.Query(), a.phoneBase(r, s)
	var err error
	switch {
	case q.Get("maquina") != "":
		found, e := a.phoneChoose(r.Context(), &v, q.Get("maquina"), q.Get("conta"))
		if e == nil && !found {
			http.NotFound(w, r)
			return
		}
		err = e
	case q.Get("sem") != "":
		v.NoMachine, v.F.Person = true, texto.Clip(strings.Join(strings.Fields(q.Get("q")), " "), maxCallerName)
	default:
		if v.Q = strings.TrimSpace(texto.Clip(q.Get("q"), maxSearchLen)); v.Q != "" {
			v.Searched = true
			v.Rows, v.More, err = a.findCallers(r.Context(), v.Q)
		}
	}
	if err != nil {
		a.internalError(w, r, "procurar quem ligou", err)
		return
	}
	a.render(w, r, http.StatusOK, "pedido-telefone", v)
}

// phoneAction: POST /painel/atendimento/novo (maquina, conta, pessoa, contato, assunto, texto, feito, fila,
// diagnostico). O erro volta na mesma página, com o que já foi escrito.
func (a *api) phoneAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if a.noTickets(w, r) {
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 32<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	ctx, v := r.Context(), a.phoneBase(r, s)
	line := func(k string) string { return strings.Join(strings.Fields(r.PostFormValue(k)), " ") }
	v.F = phoneForm{Person: line("pessoa"), Contact: line("contato"), Category: r.PostFormValue("assunto"), Text: protocol.CleanText(r.PostFormValue("texto")),
		Fixed: protocol.CleanText(r.PostFormValue("feito"))}
	account := ""
	if id := r.PostFormValue("maquina"); id != "" {
		found, err := a.phoneChoose(ctx, &v, id, r.PostFormValue("conta"))
		if err != nil {
			a.internalError(w, r, "ler o computador de quem ligou", err)
			return
		}
		if !found {
			http.NotFound(w, r)
			return
		}
		account = v.Chosen.Account
	} else {
		v.NoMachine = true
	}
	if why := v.F.check(account); why != "" {
		v.Error = "Nada foi gravado: " + why + "."
		a.render(w, r, http.StatusUnprocessableEntity, "pedido-telefone", v)
		return
	}
	n, err := a.store.CreateHelpTicket(ctx, helpdesk.Ticket{MachineID: v.MachineID, Account: account, Person: v.F.Person, Category: v.F.Category, Text: v.F.Text, Contact: v.F.Contact,
		CreatedAt: a.now(), OpenedBy: s.Username})
	if err != nil {
		a.internalError(w, r, "guardar o pedido por telefone", err)
		return
	}
	a.logger.Info("pedido por telefone", "pedido", n, "machine_id", v.MachineID, "assunto", v.F.Category, "username", s.Username, "request_id", RequestID(ctx))
	a.audit(r, s, "ajuda.telefone", v.MachineID, fmt.Sprintf("pedido %d · %s", n, protocol.HelpCategoryLabel(v.F.Category)))
	a.chromeStale()
	// O pedido já está guardado: o que falhar daqui em diante se refaz na página dele.
	after := ""
	act := func(action, text string) {
		if _, refusal, err := a.helpAct(ctx, n, action, s.Username, text); err != nil || refusal != "" {
			a.logger.Warn("pedido por telefone: a ação seguinte não foi feita", "pedido", n, "acao", action, "motivo", refusal, "error", err)
			after = "O pedido foi aberto, mas não ficou como você marcou: confira a situação dele"
		}
	}
	switch {
	case v.F.Fixed != "":
		act(helpdesk.Resolve, v.F.Fixed)
	case r.PostFormValue("fila") == "":
		act(helpdesk.Take, "")
	}
	if r.PostFormValue("diagnostico") != "" && v.F.Fixed == "" && v.CanDiag {
		if _, _, refusal, err := a.requestDiagnosis(ctx, v.MachineID, fmt.Sprintf("pedido de ajuda nº %d", n)); err != nil || refusal != "" {
			a.logger.Warn("pedido por telefone: diagnóstico não pedido", "pedido", n, "motivo", refusal, "error", err)
		}
	}
	a.tgKickResults()
	back := url.Values{"feito": {"1"}}
	if after != "" {
		back = url.Values{"erro": {after}}
	}
	http.Redirect(w, r, fmt.Sprintf("/painel/atendimento/%d?%s", n, back.Encode()), http.StatusSeeOther)
}

// check: por que o formulário não serve; "" se serve.
func (f phoneForm) check(account string) string {
	if account == "" {
		if err := protocol.CheckSuggestionText(f.Person, 2, maxCallerName, false); err != nil {
			return "quem ligou: " + err.Error()
		}
	} else if err := protocol.CheckSuggestionText(f.Person, 0, maxCallerName, false); err != nil {
		return "quem ligou: " + err.Error()
	}
	if !slices.ContainsFunc(protocol.HelpCategories, func(c struct{ ID, Label string }) bool { return c.ID == f.Category }) {
		return "escolha o assunto"
	}
	if err := protocol.CheckSuggestionText(f.Text, protocol.MinHelpText, protocol.MaxHelpText, true); err != nil {
		return "o que está acontecendo: " + err.Error()
	}
	if err := protocol.CheckSuggestionText(f.Contact, 0, protocol.MaxHelpContact, false); err != nil {
		return "o contato: " + err.Error()
	}
	if f.Fixed != "" {
		if err := protocol.CheckSuggestionText(f.Fixed, 2, protocol.MaxHelpNote, true); err != nil {
			return "o que foi feito: " + err.Error()
		}
	}
	return ""
}

func init() {
	template.Must(pages.New("pedido-telefone").Parse(`{{template "topo" .}}
<h1>Pedido por telefone</h1>
{{if or .Chosen .NoMachine}}
<div class="card"><div class="card-cab"><h2>{{if .Chosen}}{{if .Chosen.Person}}{{.Chosen.Person}}{{else}}Quem ligou{{end}}{{else}}Sem computador no patchd{{end}}</h2><a href="/painel/atendimento/novo">procurar outra pessoa</a></div>
{{with .Chosen}}<p><a href="/painel/maquinas/{{$.MachineID}}" target="_blank" rel="noopener">{{.Machine}}</a>{{if .Place}} · {{.Place}}{{end}} · <span class="{{if .On}}nivel-ok{{else}}muted{{end}}">{{.Seen}}</span></p>{{end}}
{{if .Open}}<p class="aviso atencao">Este computador já tem pedido aberto. É o mesmo caso? {{range .Open}}<br><a href="{{.Href}}">nº {{.ID}}</a> de {{.Person}}: {{.Category}} · {{.Text}}{{end}}</p>{{end}}
<form class="formulario" method="post" action="/painel/atendimento/novo"><input type="hidden" name="maquina" value="{{.MachineID}}">{{with .Chosen}}<input type="hidden" name="conta" value="{{.Account}}">{{end}}
{{if and .Chosen .Chosen.Account}}<input type="hidden" name="pessoa" value="{{.F.Person}}">{{else}}<div class="campo"><label for="tel-pessoa">Quem ligou</label><input id="tel-pessoa" name="pessoa" value="{{.F.Person}}" minlength="2" maxlength="{{.MaxPerson}}" required></div>{{end}}
<div class="campo"><label for="tel-assunto">Assunto</label><select id="tel-assunto" name="assunto" required><option value="">escolha</option>{{range .Categories}}<option value="{{.ID}}"{{if eq .ID $.F.Category}} selected{{end}}>{{.Label}}</option>{{end}}</select>
{{range .Asks}}<div class="perg perg-{{.ID}}"><p class="muted perguntar">Pergunte:{{range .Asks}} <span>{{.Ask}}</span>{{end}}</p></div>{{end}}</div>
<div class="campo"><label for="tel-texto">O que está acontecendo</label><textarea id="tel-texto" name="texto" rows="4" minlength="5" maxlength="{{.MaxText}}" required autofocus placeholder="Com as palavras da pessoa. Não escreva senhas.">{{.F.Text}}</textarea></div>
<div class="campo"><label for="tel-contato">Ramal ou contato</label><input id="tel-contato" name="contato" value="{{.F.Contact}}" maxlength="{{.MaxContact}}"></div>
<div class="campo"><label for="tel-feito">Já resolveu na ligação? O que foi feito</label><textarea id="tel-feito" name="feito" rows="2" maxlength="{{.MaxNote}}" placeholder="Em branco: o pedido fica aberto, com você.">{{.F.Fixed}}</textarea></div>
<fieldset class="escolhas"><legend>Ao abrir</legend>{{if .CanDiag}}<label class="opcao"><input type="checkbox" name="diagnostico" value="1" checked><span><b>Fazer o diagnóstico do computador agora</b><small>só lê; o resultado aparece no pedido</small></span></label>{{end}}
<label class="opcao"><input type="checkbox" name="fila" value="1"><span><b>Deixar na fila para outra pessoa atender</b></span></label></fieldset>
<p class="acoes"><button type="submit">Abrir o pedido</button></p></form></div>
{{else}}<p class="muted">Digite o nome de quem ligou, ou o nome do computador, o IP ou o patrimônio que estiver na etiqueta.</p>
<div class="card"><form class="busca" method="get" action="/painel/atendimento/novo"><input type="search" name="q" value="{{.Q}}" maxlength="100" required autofocus placeholder="maria conc, SALA-204, 192.0.2.10" aria-label="quem ligou"><button type="submit">Procurar</button></form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Pessoa</th><th>Computador</th><th>Agora</th><th></th></tr></thead><tbody>{{range .Rows}}<tr><td>{{if .Person}}<b>{{.Person}}</b>{{if ne .Person .Account}}<br><small class="muted">{{.Account}}</small>{{end}}{{else}}<span class="muted">ninguém conectado</span>{{end}}</td><td>{{.Machine}}{{if .Place}}<br><small class="muted">{{.Place}}</small>{{end}}</td><td><span class="{{if .On}}nivel-ok{{else}}muted{{end}}">{{.Seen}}</span></td><td><a class="btn" href="{{.Href}}">É este</a></td></tr>{{end}}</tbody></table></div>
{{if .More}}<p class="muted">Há mais. Escreva também o sobrenome.</p>{{end}}{{else if .Searched}}<p class="vazio"><strong>Ninguém com “{{.Q}}”</strong>Tente só o sobrenome, ou o nome do computador (na etiqueta, ou em Configurações › Sistema › Sobre).</p>{{end}}
{{if .Searched}}<p class="acoes"><a class="btn sec" href="/painel/atendimento/novo?sem=1&amp;q={{.Q}}">Abrir sem computador</a></p>{{end}}</div>{{end}}
{{template "fim" .}}`))
}
