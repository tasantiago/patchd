package api

import (
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/texto"
)

// O roteiro da casa (docs/provisionamento.md): os passos que só a equipe conhece, marcados na ficha com quem fez e quando, e o termo que a pessoa assina ao
// receber o computador. Quem escreve os dois é o administrador.

const playbookHref = provisionHref + "/roteiro"

type playbookView struct {
	pageBase
	Before, After, Terms string // o que está no formulário
	B                    provision.Playbook
	Changed              string
	MaxTerms             int
	Fields               []string
}

func (a *api) renderPlaybook(w http.ResponseWriter, r *http.Request, status int, v playbookView) {
	v.MaxTerms, v.Fields = provision.MaxTermsText, provision.TermsFields
	a.render(w, r, status, "provisionamento-roteiro", v)
}

// provisionPlaybookPage: GET /painel/provisionamento/roteiro.
func (a *api) provisionPlaybookPage(w http.ResponseWriter, r *http.Request) {
	b, err := a.store.ProvisionPlaybook(r.Context())
	if err != nil {
		a.internalError(w, r, "ler o roteiro", err)
		return
	}
	v := playbookView{pageBase: a.base(r, "Roteiro da casa", "provisionamento"), B: b, Before: strings.Join(b.Before, "\n"), After: strings.Join(b.After, "\n"), Terms: b.Terms}
	if b.UpdatedBy != "" {
		v.Changed = a.stamp(b.UpdatedAt) + ", por " + b.UpdatedBy
	}
	if r.URL.Query().Get("feito") == "gravado" {
		v.Flash = "Roteiro gravado. Vale para as fichas abertas e para as próximas; as já entregues guardam o delas."
	}
	a.renderPlaybook(w, r, http.StatusOK, v)
}

// provisionPlaybookAction: POST /painel/provisionamento/roteiro (antes, depois, termo).
func (a *api) provisionPlaybookAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	f := r.PostFormValue
	b := provision.Playbook{Terms: protocol.CleanText(f("termo")), UpdatedAt: a.now(), UpdatedBy: s.Username}
	var err error
	if b.Before, err = provision.ParseSteps(f("antes")); err == nil {
		if b.After, err = provision.ParseSteps(f("depois")); err == nil {
			err = b.Validate()
		}
	}
	if err != nil {
		v := playbookView{pageBase: a.baseFor(r.Context(), s, "Roteiro da casa", "provisionamento"), Before: f("antes"), After: f("depois"), Terms: f("termo")}
		v.Error = "Nada foi gravado: " + err.Error() + "."
		a.renderPlaybook(w, r, http.StatusUnprocessableEntity, v)
		return
	}
	if err := a.store.SaveProvisionPlaybook(r.Context(), b); err != nil {
		a.internalError(w, r, "gravar o roteiro", err)
		return
	}
	a.audit(r, s, "provisionamento.roteiro", "", fmt.Sprintf("%d passos antes, %d depois, termo com %d caracteres", len(b.Before), len(b.After), len([]rune(b.Terms))))
	http.Redirect(w, r, playbookHref+"?feito=gravado", http.StatusSeeOther)
}

// stepRow é um passo na ficha.
type stepRow struct {
	Step string
	Done bool
	Who  string // quem fez, e quando
}

type stepGroup struct {
	Title string
	Rows  []stepRow
	Left  int
	Later bool // ainda não é a hora destes: aparecem recolhidos
}

// stepGroups: os passos que valem para a ficha, com os feitos. O passo marcado que saiu do roteiro continua na lista: alguém o fez.
func (a *api) stepGroups(o provision.Order, b provision.Playbook) (out []stepGroup) {
	known := map[string]bool{}
	group := func(title string, steps []string) {
		g := stepGroup{Title: title}
		for _, s := range steps {
			known[s] = true
			row := stepRow{Step: s}
			if t := o.Done(s); t != nil {
				row.Done, row.Who = true, t.By+", "+a.stamp(t.At)
			} else {
				g.Left++
			}
			g.Rows = append(g.Rows, row)
		}
		if len(g.Rows) > 0 {
			out = append(out, g)
		}
	}
	before := provision.StepsFor(b.Before, o.ImageOS)
	if o.InstalledAt != nil { // o computador já voltou: o que não foi feito antes não se cobra mais
		before = slices.DeleteFunc(before, func(s string) bool { return o.Done(s) == nil })
	}
	group("Antes de formatar", before)
	group("Depois que ele voltar", provision.StepsFor(b.After, o.ImageOS))
	if o.InstalledAt == nil && len(out) > 0 && out[len(out)-1].Title == "Depois que ele voltar" {
		out[len(out)-1].Later = true
	}
	var gone []string
	for _, t := range o.Steps {
		if !known[t.Step] {
			gone = append(gone, t.Step)
		}
	}
	group("Feitos, e fora do roteiro de hoje", gone)
	return out
}

// provisionStepsAction: POST /painel/provisionamento/{id}/roteiro (passo: os marcados; estava: os que a página já mostrava marcados). Só muda o que a pessoa
// mudou: o passo que outra marcou enquanto esta lia fica.
func (a *api) provisionStepsAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	if o.ClosedAt != nil {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {"a ficha já está encerrada"}}.Encode(), http.StatusSeeOther)
		return
	}
	b, err := a.store.ProvisionPlaybook(r.Context())
	if err != nil {
		a.internalError(w, r, "ler o roteiro", err)
		return
	}
	known := append(provision.StepsFor(b.Before, o.ImageOS), provision.StepsFor(b.After, o.ImageOS)...)
	marked, was := r.PostForm["passo"], r.PostForm["estava"]
	var on, off []string
	for _, x := range marked {
		if slices.Contains(known, x) && !slices.Contains(was, x) {
			on = append(on, x)
		}
	}
	for _, x := range was {
		if !slices.Contains(marked, x) {
			off = append(off, x)
		}
	}
	changes, err := a.store.TickProvisionSteps(r.Context(), o.ID, on, off, s.Username, a.now())
	if err != nil {
		a.internalError(w, r, "marcar o roteiro", err)
		return
	}
	if changes != "" {
		a.audit(r, s, "provisionamento.passos", o.NewMachineID, texto.Clip(fmt.Sprintf("ficha %d · %s · %s", o.ID, o.Hostname, changes), 900))
	}
	back := provisionPath(o.ID)
	if r.PostFormValue("volta") == "entrega" {
		back = reportPath(o.ID)
	}
	http.Redirect(w, r, back+"?feito=passos#roteiro", http.StatusSeeOther)
}

// termsText: o termo com os campos da ficha.
func (a *api) termsText(terms string, o provision.Order, d provision.Delivery, to string, at time.Time) string {
	if terms == "" {
		return ""
	}
	day, _, _ := strings.Cut(a.stamp(at), " ")
	return provision.FillTerms(terms, map[string]string{"pessoa": to, "computador": d.Name, "modelo": d.Model, "tombo": o.Tombo, "serie": o.Serial, "setor": o.Unit, "sala": texto.PlaceName(o.Room),
		"predio": texto.PlaceName(o.Building), "sistema": d.System, "data": day, "ficha": fmt.Sprint(o.ID)})
}

// playbookItem: o roteiro na conferência da entrega.
func (a *api) playbookItem(ctx context.Context, o provision.Order, d *provision.Delivery, add func(string, string, string)) error {
	b, err := a.store.ProvisionPlaybook(ctx)
	if err != nil {
		return err
	}
	d.Steps = slices.Clone(o.Steps)
	steps := provision.StepsFor(b.After, o.ImageOS)
	if len(steps) == 0 {
		return nil
	}
	if left := o.Missing(steps); len(left) > 0 {
		add("Roteiro da casa", provision.Pending, "falta: "+strings.Join(left, "; "))
	} else {
		add("Roteiro da casa", provision.Pass, countOf(len(steps), "um passo feito", "%d passos feitos"))
	}
	return nil
}

func init() {
	template.Must(pages.New("prov-roteiro").Parse(`{{define "prov-roteiro"}}<div class="card" id="roteiro"><div class="card-cab"><h2>Roteiro da casa</h2></div>
{{if .CanTick}}<form method="post" action="{{.Row.Href}}/roteiro">{{with .TickBack}}<input type="hidden" name="volta" value="{{.}}">{{end}}{{end}}{{$tick := .CanTick}}
{{range .Steps}}{{if .Later}}<details class="pv-mais"><summary>{{.Title}} <span class="muted">({{len .Rows}} {{if eq (len .Rows) 1}}passo{{else}}passos{{end}})</span></summary>{{end}}<fieldset class="escolhas pv-feitos"><legend{{if .Later}} class="sr"{{end}}>{{.Title}}{{if .Left}} <span class="muted">({{if eq .Left 1}}falta 1{{else}}faltam {{.Left}}{{end}})</span>{{end}}</legend>{{range .Rows}}<label class="opcao"><input type="checkbox" name="passo" value="{{.Step}}"{{if .Done}} checked{{end}}{{if not $tick}} disabled{{end}}><span>{{.Step}}{{with .Who}}<small>{{.}}</small>{{end}}</span></label>{{if and $tick .Done}}<input type="hidden" name="estava" value="{{.Step}}">{{end}}
{{end}}</fieldset>{{if .Later}}</details>{{end}}{{end}}
{{if .CanTick}}<p class="acoes"><button type="submit" class="sec">Gravar o roteiro</button></p></form>{{end}}</div>{{end}}`))

	template.Must(pages.New("provisionamento-roteiro").Parse(`{{template "topo" .}}
<header class="maq-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Os passos que só vocês conhecem, para ninguém esquecer nenhum: aparecem em cada ficha, e quem faz marca. O que ficar por fazer sai na conferência da entrega.{{with .Changed}} Alterado em {{.}}.{{end}}</p></div></header>
{{template "pv-abas" (abasProvisionamento "roteiro")}}
{{if .Admin}}<form class="formulario pv-ficha" method="post" action="/painel/provisionamento/roteiro"><div class="card"><h2>Os passos</h2><p class="muted">Um por linha. Comece com <code>Windows:</code> ou <code>Linux:</code> o que só vale para um deles.</p>
<div class="pv-campos dois"><div class="campo"><label for="ro-antes">Antes de formatar</label><textarea id="ro-antes" name="antes" rows="8" maxlength="7000" placeholder="Combinar o horário com a pessoa&#10;Conferir a cópia dos arquivos">{{.Before}}</textarea><small class="muted">Só é cobrado do computador que já está no parque: o novo não tem o que guardar.</small></div>
<div class="campo"><label for="ro-depois">Depois que ele voltar</label><textarea id="ro-depois" name="depois" rows="8" maxlength="7000" placeholder="Windows: pôr no domínio&#10;Entrar com a pessoa e abrir o e-mail&#10;Instalar o certificado digital&#10;Configurar a impressora do andar">{{.After}}</textarea><small class="muted">O que ficar sem marcar aparece na conferência da entrega.</small></div></div></div>
<div class="card"><h2>O termo de responsabilidade</h2><p class="muted">Sai no relatório de entrega, acima das assinaturas. Em branco, o relatório sai sem ele.</p>
<div class="campo"><label for="ro-termo">Texto do termo</label><textarea id="ro-termo" name="termo" rows="10" maxlength="{{.MaxTerms}}" placeholder="Eu, {pessoa}, recebi o computador {computador}, {modelo}, de tombo {tombo} e série {serie}, para uso em serviço no setor {setor}, e respondo por ele até a devolução. {data}">{{.Terms}}</textarea><small class="muted">Os campos: {{range $i, $f := .Fields}}{{if $i}}, {{end}}<code>{{"{"}}{{$f}}{{"}"}}</code>{{end}}. O que a ficha não tiver sai como uma linha para preencher à mão.</small></div></div>
<p class="acoes"><button type="submit">Salvar</button></p></form>
{{else if or .B.Before .B.After .B.Terms}}<div class="card"><h2>Antes de formatar</h2>{{if .B.Before}}<ul>{{range .B.Before}}<li>{{.}}</li>{{end}}</ul>{{else}}<p class="muted">Nenhum passo.</p>{{end}}<h2>Depois que ele voltar</h2>{{if .B.After}}<ul>{{range .B.After}}<li>{{.}}</li>{{end}}</ul>{{else}}<p class="muted">Nenhum passo.</p>{{end}}</div>
{{if .B.Terms}}<div class="card"><h2>O termo de responsabilidade</h2><p class="help-texto">{{.B.Terms}}</p></div>{{end}}
{{else}}<p class="vazio"><strong>Ninguém escreveu o roteiro ainda</strong>Quem escreve é o administrador do painel.</p>{{end}}
{{template "fim"}}`))
}
