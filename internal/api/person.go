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
	"time"

	"github.com/tasantiago/patchd/internal/diagnose"
	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// "Quem está ligando?" (docs/quem-ligou.md): quem atende digita um pedaço do nome e vê a pessoa: onde ela
// está agora, os computadores que usa, a conta, o que ela já pediu e o resumo pronto para o chamado. Não
// guarda nada novo sobre ninguém: junta o que o patchd já sabe. Só para quem atende (perfis).

const (
	peopleURL         = "/painel/pessoas"
	maxPeopleShown    = 40
	maxPersonMachines = 10
	maxPersonDiags    = 4 // em quantos computadores procurar a situação da conta
	maxPersonAsks     = 10
	personAskAge      = 30 * 24 * time.Hour
)

func personURL(account string) string {
	return peopleURL + "/ver?" + url.Values{"conta": {account}}.Encode()
}

// personHit é uma pessoa achada na busca.
type personHit struct {
	Account, Name, Href string
	Where               string // onde está agora
	Live                bool   // num computador ligado
	Machines            int
	Last                string // o último dia em que usou algum
	last                time.Time
	now                 []equip
}

// people: todas as pessoas do domínio que o patchd conhece, pela conta em minúsculas: as conectadas agora e
// as que usaram algum computador nos últimos 180 dias.
func (a *api) people(ctx context.Context) (map[string]*personHit, []equip, error) {
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, nil, err
	}
	known, err := a.store.People(ctx)
	if err != nil {
		return nil, nil, err
	}
	by := make(map[string]*personHit, len(known))
	for _, p := range known {
		by[p.Account] = &personHit{Account: p.Account, Name: p.Name, Machines: p.Machines, last: p.Last}
	}
	for _, e := range all {
		for _, u := range e.Users {
			k := strings.ToLower(u.Account)
			if !personAccount(u, k) {
				continue
			}
			h := by[k]
			if h == nil {
				h = &personHit{Machines: 1}
				by[k] = h
			}
			h.Account, h.Name = u.Account, cmp.Or(u.DisplayName, h.Name) // a conta como o sistema a escreve
			if !slices.ContainsFunc(h.now, func(x equip) bool { return x.ID == e.ID }) {
				h.now = append(h.now, e)
			}
		}
	}
	return by, all, nil
}

// findPeople procura pelo nome ou pela conta, em qualquer ordem e sem acento. Quem está num computador ligado
// vem antes: é quem costuma estar ligando.
func (a *api) findPeople(ctx context.Context, q string) (hits []personHit, more bool, err error) {
	by, _, err := a.people(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, h := range by {
		if !helpdesk.Matches(q, h.Name, h.Account) {
			continue
		}
		h.Href, h.Name = personURL(h.Account), cmp.Or(h.Name, h.Account)
		for _, e := range h.now {
			on, seen := a.presence(e)
			if h.Where == "" || on && !h.Live {
				h.Live, h.Where = on, cmp.Or(e.Name, short(e.ID))
				if l := e.localText(); l != "" {
					h.Where += " (" + l + ")"
				}
				h.Where += ", " + seen
			}
		}
		if h.Where == "" && !h.last.IsZero() {
			h.Last = h.last.Format("02/01/2006")
		}
		hits = append(hits, *h)
	}
	slices.SortFunc(hits, func(x, y personHit) int {
		return cmp.Or(cmp.Compare(btoi(y.Live), btoi(x.Live)), cmp.Compare(btoi(y.Where != ""), btoi(x.Where != "")), y.last.Compare(x.last), strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)))
	})
	return hits[:min(len(hits), maxPeopleShown)], len(hits) > maxPeopleShown, nil
}

type peopleView struct {
	pageBase
	Q    string
	Hits []personHit
	More bool
}

// peoplePage: GET /painel/pessoas (q). Uma só: vai direto a ela.
func (a *api) peoplePage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v := peopleView{pageBase: a.baseFor(r.Context(), s, "Quem está ligando?", "pessoas"), Q: strings.TrimSpace(texto.Clip(r.URL.Query().Get("q"), maxSearchLen))}
	if v.Q != "" {
		var err error
		if v.Hits, v.More, err = a.findPeople(r.Context(), v.Q); err != nil {
			a.internalError(w, r, "procurar a pessoa", err)
			return
		}
		if len(v.Hits) == 1 {
			http.Redirect(w, r, v.Hits[0].Href, http.StatusSeeOther)
			return
		}
	}
	a.render(w, r, http.StatusOK, "pessoas", v)
}

// --- a página da pessoa ---------------------------------------------------------------------

type personMachine struct {
	ID, Name, Place, Seen, IP string
	Live                      bool
	Session                   string // como ela está nele agora
	Used                      string // "em 41 dias, desde 02/07/2026"
	Last                      string
	last                      time.Time
}

type personFinding struct{ Level, Title, Detail, Do string }

type personAsk struct {
	When, What, State, Class, Machine, Href string
	at                                      time.Time
}

type personView struct {
	pageBase
	Account, Name, Q string
	Now, Others      []personMachine
	Main             *personMachine // o computador de que ela deve estar falando
	Found            []personFinding
	FoundIn          string // onde e quando a conta foi lida
	Asks             []personAsk
	Summary          string
	ITSM, ITSMURL    string
}

var personSessions = map[string]string{protocol.SessionConsole: "na frente dele", protocol.SessionRDP: "pela Área de Trabalho Remota"}

// personData junta tudo. found falso: a conta não é de ninguém que o patchd conheça.
func (a *api) personData(ctx context.Context, account string) (v personView, found bool, err error) {
	by, all, err := a.people(ctx)
	if err != nil {
		return v, false, err
	}
	h := by[strings.ToLower(strings.TrimSpace(account))]
	if h == nil {
		return v, false, nil
	}
	v.Account, v.Name = h.Account, cmp.Or(h.Name, h.Account)
	where := make(map[string]equip, len(all))
	for _, e := range all {
		where[e.ID] = e
	}
	used, err := a.store.MachinesOfAccount(ctx, h.Account)
	if err != nil {
		return v, true, err
	}
	days := map[string]store.MachinePerson{}
	for _, m := range used {
		days[m.MachineID] = m
	}
	row := func(e equip) personMachine {
		on, seen := a.presence(e)
		m := personMachine{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), Place: e.localText(), Seen: seen, IP: e.IP, Live: on}
		if d, ok := days[e.ID]; ok {
			m.last, m.Last, m.Used = d.Last, d.Last.Format("02/01/2006"), fmt.Sprintf("em %d dia(s), desde %s", d.Days, d.First.Format("02/01/2006"))
		}
		return m
	}
	for _, e := range h.now {
		m := row(e)
		for _, u := range e.Users {
			if strings.EqualFold(u.Account, h.Account) {
				if m.Session = personSessions[u.Session]; !u.Active {
					m.Session = "sessão aberta, mas não está na frente dele"
				}
			}
		}
		v.Now = append(v.Now, m)
	}
	slices.SortStableFunc(v.Now, func(x, y personMachine) int {
		return cmp.Or(cmp.Compare(btoi(y.Live), btoi(x.Live)), cmp.Compare(btoi(y.Session == personSessions[protocol.SessionConsole]), btoi(x.Session == personSessions[protocol.SessionConsole])))
	})
	for _, m := range used {
		if e, ok := where[m.MachineID]; ok && !slices.ContainsFunc(h.now, func(x equip) bool { return x.ID == e.ID }) && len(v.Others) < maxPersonMachines {
			v.Others = append(v.Others, row(e))
		}
	}
	switch {
	case len(v.Now) > 0:
		v.Main = &v.Now[0]
	case len(v.Others) > 0:
		v.Main = &v.Others[0]
	}
	if err := a.personAccountState(ctx, &v); err != nil {
		return v, true, err
	}
	if v.Asks, err = a.personAsks(ctx, h.Account, where); err != nil {
		return v, true, err
	}
	if v.Main != nil {
		if v.Summary, _, err = a.ticketSummary(ctx, v.Main.ID, h.Account); err != nil {
			return v, true, err
		}
		if v.Summary != "" {
			v.Summary = "Pessoa: " + v.Name + " (" + v.Account + ")\n" + v.Summary
		}
		if name, address, ok := a.itsm(); ok {
			e := where[v.Main.ID]
			v.ITSM, v.ITSMURL = name, protocol.DeskFill(itsmFill(address, e.Name, e.Asset.Tombo, v.Account[strings.LastIndex(v.Account, `\`)+1:]), v.Summary)
		}
	}
	return v, true, nil
}

// onlyPerson tira do diagnóstico a conta, o certificado e as pastas de quem não é account.
func onlyPerson(d protocol.Diagnosis, account string) protocol.Diagnosis {
	other := func(who string) bool { return who != "" && !strings.EqualFold(who, account) }
	d.Accounts = slices.DeleteFunc(slices.Clone(d.Accounts), func(x protocol.DiagAccount) bool { return other(x.Account) })
	d.Certs = slices.DeleteFunc(slices.Clone(d.Certs), func(x protocol.DiagCert) bool { return other(x.Person) })
	d.Shares = slices.DeleteFunc(slices.Clone(d.Shares), func(x protocol.DiagShare) bool { return other(x.Person) })
	return d
}

// personAccountState: a conta, o certificado digital e as pastas de rede da pessoa, no diagnóstico mais novo
// que a encontrou conectada. Um só: o anterior já não diz como a conta está agora.
func (a *api) personAccountState(ctx context.Context, v *personView) error {
	var best store.MachineDiagnosis
	name := ""
	for _, m := range append(slices.Clone(v.Now), v.Others...)[:min(len(v.Now)+len(v.Others), maxPersonDiags)] {
		l, err := a.store.Diagnostics(ctx, m.ID)
		if err != nil {
			return err
		}
		for _, d := range l {
			if d.ReceivedAt.After(best.ReceivedAt) && a.now().Sub(d.ReceivedAt) < summaryDiagAge && slices.ContainsFunc(d.Data.Accounts, func(x protocol.DiagAccount) bool { return strings.EqualFold(x.Account, v.Account) }) {
				best, name = d, m.Name
			}
		}
	}
	if name == "" {
		return nil
	}
	c, err := a.diagnosisContext(ctx, best.MachineID)
	if err != nil {
		return err
	}
	d := onlyPerson(best.Data, v.Account)
	d.Certs = slices.DeleteFunc(d.Certs, func(x protocol.DiagCert) bool { return x.Person == "" }) // o do computador não é dela
	for _, f := range diagnose.Judge(protocol.Diagnosis{Accounts: d.Accounts, Certs: d.Certs, Shares: d.Shares}, diagnose.Context{Now: a.now(), OS: c.OS}) {
		v.Found = append(v.Found, personFinding{f.Level, f.Title, f.Detail, f.Do})
	}
	v.FoundIn = fmt.Sprintf("no diagnóstico de %s, em %s", a.stamp(best.ReceivedAt), name)
	return nil
}

// personAsks: o que ela pediu sozinha pela Central nos últimos 30 dias, do mais novo para o mais antigo: o
// programa que não instalou explica muita ligação.
func (a *api) personAsks(ctx context.Context, account string, where map[string]equip) ([]personAsk, error) {
	js, err := a.store.SelfServiceJobs(ctx, a.now().Add(-personAskAge), helpNumbersMax)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	if a.tpManifest != nil {
		for _, rule := range a.offerRules() {
			names[rule.ID] = rule.Name
		}
	}
	machine := func(id string) string { return cmp.Or(where[id].Name, short(id)) }
	var out []personAsk
	for _, j := range js {
		if !strings.EqualFold(strings.TrimPrefix(j.CreatedBy, store.SelfServiceAuthorPrefix), account) || len(out) >= maxPersonAsks {
			continue
		}
		_, what := ssWhat(j, names, a.panelLocation())
		if j.Type == jobs.TypeQuickFix {
			what = quickFixLabel(jobQuickFix(j))
		}
		k := personAsk{at: j.CreatedAt, When: ago(a.now().Sub(j.CreatedAt)), What: what, State: stateLabel(j.State), Class: j.State, Machine: machine(j.MachineID), Href: machinePath(j.MachineID) + "?aba=tarefas"}
		if j.Detail != "" && (j.State == jobs.StateFailed || j.State == jobs.StatePostponed) {
			k.State += ": " + texto.Clip(strings.Join(strings.Fields(j.Detail), " "), 160)
		}
		out = append(out, k)
	}
	return out, nil
}

// personPage: GET /painel/pessoas/ver (conta).
func (a *api) personPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v, found, err := a.personData(r.Context(), r.URL.Query().Get("conta"))
	if err != nil {
		a.internalError(w, r, "ler o que se sabe da pessoa", err)
		return
	}
	if !found {
		a.render(w, r, http.StatusNotFound, "pessoas", peopleView{pageBase: a.baseFor(r.Context(), s, "Quem está ligando?", "pessoas"), Q: strings.TrimSpace(texto.Clip(r.URL.Query().Get("conta"), maxSearchLen))})
		return
	}
	v.pageBase = a.baseFor(r.Context(), s, v.Name, "pessoas")
	a.render(w, r, http.StatusOK, "pessoa", v)
}

const peopleSearch = `{{define "pessoas-busca"}}<form class="busca" method="get" action="/painel/pessoas"><label for="pe-q" class="sr">Nome ou conta de quem ligou</label><input id="pe-q" type="search" name="q" value="{{.}}" maxlength="100" placeholder="Um pedaço do nome ou da conta. Ex.: maria conc" autocomplete="off"><button type="submit">Procurar</button></form>{{end}}`

func init() {
	template.Must(pages.New("pessoas").Parse(`{{template "topo" .}}
<h1>Quem está ligando?</h1>
<p class="muted">Digite um pedaço do nome: aparece onde a pessoa está agora, os computadores dela e o resumo pronto para o chamado.</p>
{{template "pessoas-busca" .Q}}
{{if .Hits}}<div class="card"><div class="tabela"><table><thead><tr><th>Pessoa</th><th>Onde está</th><th>Computadores</th></tr></thead><tbody>
{{range .Hits}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a>{{if ne .Name .Account}}<br><small class="muted">{{.Account}}</small>{{end}}</td>
<td class="col-texto">{{if .Where}}<span class="{{if .Live}}nivel-ok{{else}}muted{{end}}">{{.Where}}</span>{{else if .Last}}<span class="muted">em nenhum agora; usou um em {{.Last}}</span>{{else}}—{{end}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div></div>
{{if .More}}<p class="muted">Há mais gente com esse nome: escreva mais um pedaço.</p>{{end}}
{{else if .Q}}<p class="vazio"><strong>Ninguém com “{{.Q}}”</strong>O patchd conhece quem usou um computador com agente nos últimos 180 dias, com a conta do domínio. É o nome de um computador? <a href="/painel/inventario?q={{.Q}}">Procure nos equipamentos</a>.</p>{{end}}
{{template "fim" .}}`))
	template.Must(pages.New("pessoa").Parse(`{{template "topo" .}}
<h1>{{.Name}}</h1><p class="muted"><code>{{.Account}}</code></p>
{{template "sistemas-fora" .Badges.Down}}
<div class="card"><div class="card-cab"><h2>Onde está agora</h2></div>
{{if .Now}}{{range .Now}}<p><a href="/painel/maquinas/{{.ID}}"><b>{{.Name}}</b></a>{{if .Place}} · {{.Place}}{{end}} · <span class="{{if .Live}}nivel-ok{{else}}muted{{end}}">{{.Seen}}</span>{{if .Session}} · {{.Session}}{{end}}{{if .IP}} · <span class="muted">{{.IP}}</span>{{end}}</p>{{end}}
{{else}}<p>Em nenhum computador com o agente.{{if .Main}} O último foi o <a href="/painel/maquinas/{{.Main.ID}}"><b>{{.Main.Name}}</b></a>, em {{.Main.Last}}.{{end}}</p>{{end}}
{{with .Main}}<p class="acoes"><a class="btn" href="/painel/maquinas/{{.ID}}">Abrir o {{.Name}}</a> <a class="btn sec" href="/painel/maquinas/{{.ID}}?aba=diagnostico">Diagnóstico</a> <a class="btn sec" href="/painel/maquinas/{{.ID}}?aba=tempo">O que mudou nele</a>{{if $.Tickets}} <a class="btn sec" href="/painel/atendimento/novo?maquina={{.ID}}&amp;conta={{$.Account}}">Abrir pedido</a>{{end}}</p>{{end}}</div>
{{if .Found}}<div class="card"><div class="card-cab"><h2>A conta dela</h2><span class="muted">{{.FoundIn}}</span></div><ul class="achados">{{range .Found}}<li class="{{.Level}}"><b>{{.Title}}</b>{{if .Detail}} <span class="muted">{{.Detail}}</span>{{end}}{{if .Do}}<span class="faz">{{.Do}}</span>{{end}}</li>{{end}}</ul></div>
{{else if .Main}}<p class="muted">Conta bloqueada ou senha vencida? Aparece aqui depois de um <a href="/painel/maquinas/{{.Main.ID}}?aba=diagnostico">diagnóstico</a> feito com a pessoa conectada.</p>{{end}}
{{if .Asks}}<div class="card"><div class="card-cab"><h2>O que ela pediu pela Central</h2><span class="muted">30 dias</span></div><div class="tabela"><table><thead><tr><th>Quando</th><th>O quê</th><th>Onde</th><th>Resultado</th></tr></thead><tbody>
{{range .Asks}}<tr><td class="nowrap">{{.When}}</td><td class="col-texto">{{.What}}</td><td><a href="{{.Href}}">{{.Machine}}</a></td><td class="col-texto"><span class="job {{.Class}}">{{.State}}</span></td></tr>{{end}}</tbody></table></div></div>{{end}}
{{if .Others}}<div class="card"><div class="card-cab"><h2>{{if .Now}}Outros computadores que ela usou{{else}}Computadores que ela usou{{end}}</h2></div><div class="tabela"><table><thead><tr><th>Computador</th><th>Local</th><th>Último uso</th><th>Quanto</th><th>Agora</th></tr></thead><tbody>
{{range .Others}}<tr><td><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a></td><td>{{or .Place "—"}}</td><td class="nowrap">{{.Last}}</td><td>{{.Used}}</td><td class="col-texto">{{.Seen}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{if .Summary}}<div class="card"><div class="card-cab"><h2>Resumo para o chamado</h2></div><p class="muted">Um clique no texto seleciona tudo; Ctrl+C copia (⌘C no Mac).</p><pre class="comando copiar">{{.Summary}}</pre>
{{if .ITSMURL}}<p class="acoes"><a class="btn" href="{{.ITSMURL}}" target="_blank" rel="noopener noreferrer">Abrir o {{.ITSM}}</a></p>{{end}}</div>{{end}}
{{template "pessoas-busca" ""}}
{{template "fim" .}}`))
	template.Must(pages.Parse(peopleSearch))
}
