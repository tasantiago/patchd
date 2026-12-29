package api

import (
	"cmp"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/pkgcache"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Antes de formatar (docs/antes-de-formatar.md): o que só existe neste computador e se perde quando ele é formatado ou trocado, numa folha para
// conferir com a pessoa. O agente lê tamanhos, quantidades e datas; o resto o servidor já sabia.

const maxFormatPrograms = 300

type formatItem struct {
	Name, Size, Files, Note, Where string
	bytes                          int64
}

type formatPerson struct {
	Name  string
	Total string
	Items []formatItem
	bytes int64
}

type formatView struct {
	pageBase
	ID, Name, Model, Serial, Tombo, User, Local string
	CanAsk                                      bool
	Refusal, Waiting, Failed                    string
	Has                                         bool
	When, Extra                                 string
	Stale                                       bool
	Empty                                       bool
	People                                      []formatPerson
	Roots                                       *formatPerson
	Remote                                      []string // contas cuja pasta mora na rede
	Shares                                      []protocol.DiagShare
	Printers                                    []protocol.DiagPrinter
	DiagWhen                                    string
	Programs                                    []string
	MorePrograms                                int
	Notes                                       []string
	Provision, ProvisionText                    string // a ficha de provisionamento aberta, ou o caminho para abrir uma
}

func formatPath(id string) string { return machinePath(id) + "/formatar" }

// formatPage: GET /painel/maquinas/{id}/formatar.
func (a *api) formatPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ctx := r.PathValue("id"), r.Context()
	fail := func(what string, err error) { a.internalError(w, r, what, err) }
	all, err := a.equipByID(ctx)
	if err != nil {
		fail("ler os computadores", err)
		return
	}
	e, ok := all[id]
	if !ok {
		http.NotFound(w, r)
		return
	}
	v := formatView{pageBase: a.baseFor(ctx, s, "Antes de formatar", "inventario"), ID: id, Name: cmp.Or(e.Name, short(id)), Model: texto.Model(e.Manufacturer, e.Model), Serial: e.Serial,
		Tombo: e.Asset.Tombo, User: strings.Join(whoUses(e), ", "), Local: e.localText()}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		fail("ler o que o agente sabe fazer", err)
		return
	}
	switch {
	case a.jobKey == nil:
		v.Refusal = "O servidor está sem a chave de jobs."
	case !slices.Contains(caps, protocol.CapabilityOnlyHereQueries):
		v.Refusal = "O agente deste computador é anterior a esta leitura: atualize o agente."
	default:
		v.CanAsk = true
	}
	q, j, asked, err := a.store.LastAnswer(ctx, id, jobs.SensorOnlyHere)
	if err != nil {
		fail("ler a resposta do computador", err)
		return
	}
	if asked {
		value, extra, _ := answerOf(j)
		switch {
		case !jobs.Final(j.State):
			v.Waiting, v.Refresh = "Lendo o computador. Com ele ligado e na rede, leva de alguns segundos a três minutos.", 10
		case j.State != jobs.StateDone || value != jobs.HereSome && value != jobs.HereNone:
			v.Failed = strings.TrimSuffix(value+". "+extra, ". ")
		default:
			v.Has, v.When, v.Extra, v.Stale = true, a.stamp(q.CreatedAt), extra, a.now().Sub(q.CreatedAt) > 24*time.Hour
			if err := a.formatItems(r, q.ID, &v); err != nil {
				fail("ler o que só existe no computador", err)
				return
			}
			v.Empty = len(v.People) == 0 && v.Roots == nil
		}
	}
	diags, err := a.store.Diagnostics(ctx, id)
	if err != nil {
		fail("ler o diagnóstico", err)
		return
	}
	if len(diags) > 0 {
		d := diags[0]
		v.DiagWhen, v.Shares = a.stamp(d.Data.CollectedAt), d.Data.Shares
		if d.Data.Printing != nil {
			v.Printers = d.Data.Printing.Printers
		}
	}
	inv, ok, err := a.store.LatestInventory(ctx, id)
	if err != nil {
		fail("ler o inventário", err)
		return
	}
	if ok {
		v.Programs = programsToReinstall(inv)
		v.MorePrograms = max(len(v.Programs)-maxFormatPrograms, 0)
		v.Programs = v.Programs[:len(v.Programs)-v.MorePrograms]
	}
	notes, err := a.store.MachineNotes(ctx, id)
	if err != nil {
		fail("ler as anotações", err)
		return
	}
	for _, n := range notes {
		if n.Pinned {
			v.Notes = append(v.Notes, n.Text)
		}
	}
	v.Provision, v.ProvisionText = provisionHref+"/nova?"+url.Values{"maquina": {id}}.Encode(), "Abrir a ficha de provisionamento"
	if open, err := a.openProvision(ctx, provision.Order{MachineID: id}); err != nil {
		fail("ler as fichas de provisionamento", err)
		return
	} else if open != nil {
		v.Provision, v.ProvisionText = provisionPath(open.ID), "Ficha de provisionamento nº "+strconv.FormatInt(open.ID, 10)
	}
	a.render(w, r, http.StatusOK, "antes-de-formatar", v)
}

// formatItems separa a resposta por pessoa, a que tem mais primeiro.
func (a *api) formatItems(r *http.Request, question int64, v *formatView) error {
	people := map[string]*formatPerson{}
	err := a.store.EachQuestionItem(r.Context(), question, func(it store.QuestionItem) error {
		if it.Key == jobs.HereRemote {
			v.Remote = append(v.Remote, it.User)
			return nil
		}
		who := it.User
		if it.Key == jobs.HereCert { // o certificado vem com o domínio; a pasta da conta, sem
			who = who[strings.LastIndex(who, `\`)+1:]
		}
		k := strings.ToLower(who)
		p := people[k]
		if p == nil {
			p = &formatPerson{Name: who}
			people[k] = p
		}
		x := formatItem{Name: it.Name, Note: it.Note, Where: it.Where}
		if n, err := strconv.ParseInt(it.Version, 10, 64); err == nil && n >= 0 {
			x.bytes, x.Size = n, pkgcache.Bytes(n)
		}
		switch n, _ := strconv.Atoi(it.Source); {
		case it.Key == jobs.HereMail:
			x.Name = "Correio guardado no computador: " + x.Name
		case it.Key == jobs.HereBase:
			x.Name = "Banco de dados: " + x.Name
		case it.Key == jobs.HereCert:
			x.Name, x.Where = "Certificado digital: "+x.Name, ""
			x.Note = strings.TrimSuffix(it.Where+"; "+it.Note, "; ") + ". Se ele estiver num token ou cartão, não se perde; se foi instalado por arquivo, guarde o arquivo e a senha"
		case n == 1:
			x.Files = "1 arquivo"
		case n > 1:
			x.Files = strconv.Itoa(n) + " arquivos"
		}
		if it.Key == jobs.HereFolder || it.Key == jobs.HereRoot { // o .pst e o banco já estão somados na pasta deles
			p.bytes += x.bytes
		}
		p.Items = append(p.Items, x)
		return nil
	})
	if err != nil {
		return err
	}
	for k, p := range people {
		if p.bytes > 0 {
			p.Total = pkgcache.Bytes(p.bytes)
		}
		slices.SortStableFunc(p.Items, func(x, y formatItem) int { return cmp.Compare(y.bytes, x.bytes) })
		if k == "" {
			v.Roots = p
			continue
		}
		v.People = append(v.People, *p)
	}
	slices.SortFunc(v.People, func(x, y formatPerson) int {
		return cmp.Or(cmp.Compare(y.bytes, x.bytes), strings.Compare(x.Name, y.Name))
	})
	return nil
}

// programsToReinstall: os programas do computador, sem os que são parte de outro. No Linux, só os que aparecem no menu.
func programsToReinstall(inv protocol.InventoryReport) []string {
	var out []string
	for _, s := range inv.Software {
		if s.Auxiliary() || inv.OS.Family == "linux" && s.Title == "" {
			continue
		}
		out = append(out, strings.TrimSpace(s.Shown()+" "+s.Version))
	}
	slices.SortFunc(out, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
	return slices.Compact(out)
}

// formatAction: POST /painel/maquinas/{id}/formatar: pede a leitura, e o diagnóstico junto, pelas impressoras e pastas de rede.
func (a *api) formatAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ctx := r.PathValue("id"), r.Context()
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		a.internalError(w, r, "ler o que o agente sabe fazer", err)
		return
	}
	_, j, asked, err := a.store.LastAnswer(ctx, id, jobs.SensorOnlyHere)
	if err != nil {
		a.internalError(w, r, "ler a resposta do computador", err)
		return
	}
	back := func() { http.Redirect(w, r, formatPath(id), http.StatusSeeOther) }
	if a.jobKey == nil || !slices.Contains(caps, protocol.CapabilityOnlyHereQueries) || asked && !jobs.Final(j.State) { // a página diz por quê
		back()
		return
	}
	raw, err := jsonParams(jobs.QueryParams{Sensor: jobs.SensorOnlyHere})
	if err != nil {
		a.internalError(w, r, "montar a pergunta", err)
		return
	}
	names, err := a.machineNames(ctx)
	if err != nil {
		a.internalError(w, r, "listar máquinas", err)
		return
	}
	qid, err := a.store.CreateQuestion(ctx, store.Question{Sensor: jobs.SensorOnlyHere, Target: "a máquina " + cmp.Or(names[id], short(id)), Machines: 1, CreatedBy: s.Username})
	if err != nil {
		a.internalError(w, r, "gravar a pergunta", err)
		return
	}
	_, err = jobs.Issue(ctx, a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeQuery, TTL: questionTTL, By: s.Username, Params: raw, QuestionID: qid}, a.now())
	if errors.Is(err, jobs.ErrMachineUnavailable) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		a.internalError(w, r, "criar o job da pergunta", err)
		return
	}
	a.audit(r, s, "formatar.ler", id, "o que só existe no computador, antes de formatar")
	if _, _, _, err := a.requestDiagnosis(ctx, id, s.Username); err != nil { // é um extra: a leitura já foi pedida
		a.logger.Error("antes de formatar: pedir o diagnóstico", "machine_id", id, "error", err, "request_id", RequestID(ctx))
	}
	back()
}

func init() {
	template.Must(pages.New("antes-de-formatar").Parse(`{{define "formatar-itens"}}<div class="tabela"><table><thead><tr><th><span class="sr">Guardado</span></th><th>O que</th><th>Tamanho</th><th>Detalhes</th></tr></thead><tbody>
{{range .}}<tr><td class="feito"><span aria-hidden="true"></span></td><td>{{.Name}}{{if and .Where (ne .Where .Name)}}<br><small class="muted">{{.Where}}</small>{{end}}</td><td class="nowrap">{{or .Size "—"}}{{with .Files}}<br><small class="muted">{{.}}</small>{{end}}</td><td>{{.Note}}</td></tr>{{end}}</tbody></table></div>{{end}}{{template "topo" .}}<div class="visita folha-f">
<p class="so-tela"><a href="/painel/maquinas/{{.ID}}">← {{.Name}}</a> · <a href="{{.Provision}}">{{.ProvisionText}}</a></p>
<h1>Antes de formatar: {{.Name}}</h1>
<p class="muted">{{with .User}}{{.}} · {{end}}{{with .Local}}{{.}} · {{end}}{{with .Model}}{{.}} · {{end}}{{with .Serial}}série {{.}} · {{end}}{{with .Tombo}}tombo {{.}} · {{end}}{{if .When}}lido em {{.When}}{{else}}ainda não foi lido{{end}}</p>
{{if .Waiting}}<p class="aviso ok" role="status">{{.Waiting}}</p>{{end}}{{if .Failed}}<p class="aviso atencao" role="alert">A leitura não terminou: {{.Failed}}</p>{{end}}{{if .Refusal}}<p class="aviso atencao so-tela">{{.Refusal}}</p>{{end}}
{{if .Stale}}<p class="aviso atencao"><b>Esta leitura não é de hoje.</b> Leia de novo no dia de formatar.</p>{{end}}{{with .Extra}}<p class="aviso atencao" role="alert">Atenção: {{.}}.</p>{{end}}
{{if and .CanAsk (not .Waiting)}}<form class="so-tela" method="post" action="/painel/maquinas/{{.ID}}/formatar"><button type="submit">{{if .Has}}Ler de novo{{else}}Ler o computador{{end}}</button> <span class="muted">Só tamanhos, quantidades e datas. Nenhum arquivo é aberto nem copiado.</span></form>{{end}}
{{if .Has}}{{if .Empty}}<p class="vazio"><strong>Nada só aqui.</strong>As contas deste computador não têm arquivos fora do servidor.</p>{{end}}
{{range .People}}<div class="card"><div class="card-cab"><h2>{{.Name}}</h2><span class="muted">{{.Total}}</span></div>{{template "formatar-itens" .Items}}</div>{{end}}
{{with .Roots}}<div class="card"><div class="card-cab"><h2>Fora das pastas das pessoas</h2><span class="muted">{{.Total}}</span></div>{{template "formatar-itens" .Items}}</div>{{end}}
{{if .Remote}}<p class="muted">Moram na rede, e não se perdem: a pasta de {{range $i, $u := .Remote}}{{if $i}}, {{end}}{{$u}}{{end}}.</p>{{end}}{{end}}
<div class="card"><div class="card-cab"><h2>Pergunte à pessoa</h2><span class="muted">o patchd não lê isto</span></div><ul class="motivos-v">
<li><b>Favoritos e senhas do navegador:</b> estão numa conta sincronizada, ou só aqui?</li><li><b>Notas autoadesivas, assinatura do e-mail, modelos do Word</b> e dicionário pessoal.</li>
<li><b>Certificado digital instalado por arquivo:</b> ela tem o arquivo e a senha? Sem os dois, é preciso emitir outro.</li><li><b>Programa com licença presa ao computador</b> (scanner, banco, sistema antigo): desative antes.</li></ul></div>
{{if or .Shares .Printers}}<div class="card"><div class="card-cab"><h2>Refazer depois</h2><span class="muted">do diagnóstico de {{.DiagWhen}}</span></div><ul class="motivos-v">
{{range .Shares}}<li>Pasta de rede {{with .Drive}}<b>{{.}}</b> {{end}}<code>{{.Path}}</code>{{with .Person}} <small class="muted">{{.}}</small>{{end}}</li>{{end}}{{range .Printers}}<li>Impressora {{.Name}}{{if .Default}} <b>(a padrão)</b>{{end}}</li>{{end}}</ul></div>{{end}}
{{if .Notes}}<div class="card"><div class="card-cab"><h2>Anotações da equipe</h2></div><ul class="motivos-v">{{range .Notes}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if .Programs}}<div class="card"><div class="card-cab"><h2>Programas instalados hoje</h2><span class="muted">{{len .Programs}}</span></div><ul class="programas-f">{{range .Programs}}<li>{{.}}</li>{{end}}</ul>{{if .MorePrograms}}<p class="muted">E mais {{.MorePrograms}}.</p>{{end}}</div>{{end}}
<p class="so-tela muted">Para levar no papel: Ctrl+P (⌘P no Mac).</p></div>
{{template "fim" .}}`))
}
