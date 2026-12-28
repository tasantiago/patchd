package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/compliance"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// O relatório de entrega e conformidade (docs/provisionamento.md): o que foi pedido na ficha contra o que o computador é agora, numa folha para conferir
// e assinar. Na entrega ele fica guardado como estava: o que o computador virar depois não muda o que foi entregue.

// deliveryFresh: por quanto tempo o último contato serve para dizer que o agente está falando.
const deliveryFresh = 24 * time.Hour

func reportPath(id int64) string { return provisionPath(id) + "/entrega" }

// conformity confere o computador que voltou com o que a ficha pede.
func (a *api) conformity(ctx context.Context, o provision.Order, e equip) (d provision.Delivery, err error) {
	inv, _, err := a.store.LatestInventory(ctx, e.ID)
	if err != nil {
		return d, err
	}
	d.Name, d.System, d.Model, d.Agent = cmp.Or(e.Name, short(e.ID)), strings.TrimSpace(inv.OS.Name+" "+inv.OS.Version), strings.TrimSpace(e.Manufacturer+" "+e.Model), e.Agent
	d.System = cmp.Or(d.System, e.OS)
	add := func(label, result, text string) {
		d.Items = append(d.Items, provision.Item{Label: label, Result: result, Text: texto.Clip(text, 500)})
	}
	pass := func(ok bool) string {
		if ok {
			return provision.Pass
		}
		return provision.Pending
	}

	name := firstLabel(e.Name)
	if strings.EqualFold(name, o.Hostname) {
		add("Nome na rede", provision.Pass, name)
	} else {
		add("Nome na rede", provision.Pending, "está como "+cmp.Or(name, "—")+"; a ficha pede "+o.Hostname)
	}
	if err := a.systemItem(ctx, o, inv, add); err != nil {
		return d, err
	}
	add("Contato com o patchd", pass(a.now().Sub(e.LastSeen) <= deliveryFresh), "último em "+a.stamp(e.LastSeen))
	if err := a.domainItem(ctx, o, e.ID, add); err != nil {
		return d, err
	}
	if err := a.updatesItem(ctx, e.ID, add); err != nil {
		return d, err
	}
	if err := a.securityItems(ctx, e.ID, inv, add); err != nil {
		return d, err
	}
	a.antivirusItem(ctx, o, e.ID, add)
	if err := a.standardItem(ctx, e.ID, add); err != nil {
		return d, err
	}
	if a.localAdminDays() > 0 && inv.OS.Family == "windows" {
		list, err := a.store.LocalAdminPasswords(ctx, e.ID)
		if err != nil {
			return d, err
		}
		if slices.ContainsFunc(list, func(l store.LocalAdminPassword) bool { return l.State == store.BIOSActive }) {
			add("Senha do administrador local", provision.Pass, "única, guardada pelo patchd")
		} else {
			add("Senha do administrador local", provision.Pending, "o patchd ainda não a trocou por uma só dele")
		}
	}

	if err := a.playbookItem(ctx, o, &d, add); err != nil {
		return d, err
	}
	d.Replaced = o.Replaces
	now := programSetOf(inv)
	d.Programs = len(now)
	if ref := before(o); ref != "" && ref != e.ID {
		old, had, err := a.store.LatestInventory(ctx, ref)
		if err != nil {
			return d, err
		}
		if had && old.OS.Family == inv.OS.Family { // de Windows para Linux, a lista inteira seria diferente
			for k, shown := range programSetOf(old) {
				if _, ok := now[k]; !ok {
					d.Lost = append(d.Lost, shown)
				}
			}
			slices.SortFunc(d.Lost, func(x, y string) int { return strings.Compare(strings.ToLower(x), strings.ToLower(y)) })
			d.Lost = d.Lost[:min(len(d.Lost), provision.MaxLost)]
		}
		if d.Redo, err = a.toRedo(ctx, ref, e.ID); err != nil {
			return d, err
		}
	}
	return d, nil
}

// toRedo: as impressoras e as pastas de rede que o diagnóstico viu no computador de antes e não vê no que voltou. É o que a pessoa procura primeiro.
func (a *api) toRedo(ctx context.Context, before, now string) (out []string, err error) {
	read := func(id string) (d protocol.Diagnosis, ok bool, err error) {
		l, err := a.store.Diagnostics(ctx, id)
		if err != nil || len(l) == 0 {
			return d, false, err
		}
		return l[0].Data, true, nil
	}
	old, ok, err := read(before)
	if err != nil || !ok {
		return nil, err
	}
	cur, _, err := read(now)
	if err != nil {
		return nil, err
	}
	have := map[string]bool{}
	for _, s := range cur.Shares {
		have[strings.ToLower(strings.TrimRight(s.Path, `\/`))] = true
	}
	if cur.Printing != nil {
		for _, p := range cur.Printing.Printers {
			have["i\x00"+strings.ToLower(p.Name)] = true
		}
	}
	add := func(key, text string) {
		if !have[key] && len(out) < provision.MaxLost {
			have[key] = true // a mesma pasta, de duas pessoas, aparece uma vez
			out = append(out, texto.Clip(texto.Clean(text), 300))
		}
	}
	if old.Printing != nil {
		for _, p := range old.Printing.Printers {
			if protocol.VirtualPrinter(p.Name) {
				continue
			}
			add("i\x00"+strings.ToLower(p.Name), "Impressora "+p.Name+map[bool]string{true: " (a padrão)"}[p.Default])
		}
	}
	for _, s := range old.Shares {
		add(strings.ToLower(strings.TrimRight(s.Path, `\/`)), strings.TrimSpace("Pasta de rede "+s.Drive)+" "+s.Path)
	}
	return out, nil
}

// programSetOf: os programas que uma pessoa reconhece, sem a versão.
func programSetOf(inv protocol.InventoryReport) map[string]string {
	out := map[string]string{}
	for _, s := range inv.Software {
		if s.Auxiliary() || inv.OS.Family == "linux" && s.Title == "" {
			continue
		}
		if n := strings.TrimSpace(s.Shown()); n != "" {
			out[strings.ToLower(n)] = n
		}
	}
	return out
}

func (a *api) systemItem(ctx context.Context, o provision.Order, inv protocol.InventoryReport, add func(string, string, string)) error {
	system := strings.TrimSpace(inv.OS.Name + " " + inv.OS.Version)
	if inv.OS.Family == "" {
		add("Sistema", provision.NotSeen, "o computador ainda não mandou o inventário")
		return nil
	}
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		return err
	}
	image := provision.Image{OS: o.ImageOS}
	for _, i := range images {
		if i.ID == o.ImageID {
			image = i
		}
	}
	switch {
	case inv.OS.Family != image.OS:
		add("Sistema", provision.Pending, system+"; a imagem da ficha é "+osLabel(image.OS))
	case image.OS == provision.Windows && image.Edition != "" && !strings.Contains(strings.ToLower(inv.OS.Name), strings.ToLower(image.Edition)):
		add("Sistema", provision.Pending, system+"; a imagem da ficha é "+image.Edition)
	default:
		add("Sistema", provision.Pass, system)
	}
	return nil
}

// domainItem: o computador está no domínio que a imagem pede. Quem sabe é o último diagnóstico dele.
func (a *api) domainItem(ctx context.Context, o provision.Order, id string, add func(string, string, string)) error {
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(images, func(i provision.Image) bool { return i.ID == o.ImageID })
	if i < 0 || images[i].Answer.Domain == "" {
		return nil
	}
	const label = "Domínio"
	want := images[i].Answer.Domain
	l, err := a.store.Diagnostics(ctx, id)
	if err != nil {
		return err
	}
	if len(l) == 0 || l[0].Data.Domain == nil {
		add(label, provision.NotSeen, "faça o diagnóstico do computador para conferir se ele está no "+want)
		return nil
	}
	switch d := l[0].Data.Domain; {
	case !d.Joined:
		add(label, provision.Pending, "fora do domínio; a imagem pede o "+want)
	case !strings.EqualFold(d.Name, want):
		add(label, provision.Pending, "no domínio "+d.Name+"; a imagem pede o "+want)
	case d.SecureChannel != nil && !*d.SecureChannel:
		add(label, provision.Pending, "no domínio "+d.Name+", e o controlador não o reconhece")
	default:
		add(label, provision.Pass, d.Name)
	}
	return nil
}

func (a *api) updatesItem(ctx context.Context, id string, add func(string, string, string)) error {
	const label = "Atualizações"
	if a.compliance == nil {
		add(label, provision.NotSeen, "o servidor está sem o catálogo de correções")
		return nil
	}
	d, ok, err := a.compliance.Detail(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		add(label, provision.NotSeen, "ainda não avaliado")
		return nil
	}
	switch compliance.State(d.State) {
	case compliance.StateOK:
		add(label, provision.Pass, "em dia")
	case compliance.StateMissing:
		text := strings.Join(d.Reasons, "; ")
		if d.Pending > 0 {
			text = fmt.Sprintf("%d %s faltando", d.Pending, compliance.Unit(d.Pending, d.PendingUnit))
			if d.Exploited > 0 {
				text += fmt.Sprintf(", %d com exploração conhecida", d.Exploited)
			}
		}
		add(label, provision.Pending, text)
	case compliance.StateReboot:
		add(label, provision.Pending, "falta reiniciar")
	default:
		add(label, provision.NotSeen, cmp.Or(strings.Join(d.Reasons, "; "), "ainda não avaliado"))
	}
	return nil
}

// securityItems: uma linha por defesa fora do lugar; tudo certo, uma linha só.
func (a *api) securityItems(ctx context.Context, id string, inv protocol.InventoryReport, add func(string, string, string)) error {
	p, ok, err := a.store.Posture(ctx, id)
	if err != nil {
		return err
	}
	if !ok {
		add("Segurança", provision.NotSeen, "o agente ainda não informou")
		return nil
	}
	good, bad := 0, 0
	for _, r := range posture.Evaluate(p.Data, postureMachine(p.Data.OS, inv.Hardware), a.posturePolicy()) {
		switch r.Level {
		case posture.Bad, posture.Warn:
			bad++
			add("Segurança: "+r.Check.Label, provision.Pending, r.Detail)
		case posture.OK:
			good++
		}
	}
	if bad == 0 {
		add("Segurança", provision.Pass, fmt.Sprintf("%d conferências em ordem", good))
	}
	return nil
}

// antivirusItem: o computador aparece no Trend Vision One, onde ele é usado.
func (a *api) antivirusItem(ctx context.Context, o provision.Order, id string, add func(string, string, string)) {
	db, ok := a.visionOneDB()
	if !ok {
		return
	}
	c, err := db.VisionOneConfig(ctx)
	if err != nil || !c.Enabled || c.LastSync == nil {
		return
	}
	const label = "Antivírus no Vision One"
	eps, err := db.VisionOneEndpointsOf(ctx, id)
	switch {
	case err != nil:
		add(label, provision.NotSeen, "não deu para ler agora")
	case len(eps) > 0:
		add(label, provision.Pass, "aparece no console")
	case o.InstalledAt != nil && c.LastSync.Before(*o.InstalledAt):
		add(label, provision.NotSeen, "a última sincronização é de antes de ele voltar")
	default:
		add(label, provision.Pending, "não aparece no console: confira se o antivírus foi instalado")
	}
}

// standardItem: os programas que a Padronização pede para este computador e para quem já entrou nele.
func (a *api) standardItem(ctx context.Context, id string, add func(string, string, string)) error {
	const label = "Programas do setor"
	policies, err := a.store.StandardizationPolicies(ctx)
	if err != nil {
		return err
	}
	if len(policies) == 0 {
		return nil
	}
	states, err := a.store.StandardizationStates(ctx)
	if err != nil {
		return err
	}
	seen, total := false, map[string]bool{}
	for _, s := range states {
		if s.MachineID != id {
			continue
		}
		seen = true
		for _, app := range s.Plan.Apps {
			n := cmp.Or(app.Name, app.App)
			total[n] = total[n] || app.State != "em_dia"
		}
	}
	var missing []string
	for n, wrong := range total {
		if wrong {
			missing = append(missing, n)
		}
	}
	slices.Sort(missing)
	switch {
	case !seen:
		add(label, provision.NotSeen, "a Padronização confere quando a pessoa entra no computador")
	case len(missing) > 0:
		add(label, provision.Pending, "faltam: "+strings.Join(missing, ", "))
	case len(total) == 0:
		add(label, provision.Pass, "nenhum pedido para ele")
	default:
		add(label, provision.Pass, fmt.Sprintf("%d em dia", len(total)))
	}
	return nil
}

type reportView struct {
	pageBase
	Row       provisionRow
	D         provision.Delivery
	Rows      []reportItem
	When      string
	Delivered bool
	Pending   int
	Facts     []paramRow
	Target    []paramRow
	Path      []paramRow // o caminho: quem abriu, quem autorizou, quando voltou
	MaxNote   int
	Units     []string
	Places    []string
	Steps     []stepGroup // para marcar aqui mesmo, antes de entregar
	CanTick   bool
	TickBack  string
	Done      []stepRow // os passos feitos, no relatório
}

type reportItem struct{ Label, Result, Class, Text string }

// provisionReportPage: GET /painel/provisionamento/{id}/entrega.
func (a *api) provisionReportPage(w http.ResponseWriter, r *http.Request) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	a.reportPage(w, r, o, "")
}

func (a *api) reportPage(w http.ResponseWriter, r *http.Request, o provision.Order, problem string) {
	ctx := r.Context()
	if o.State != provision.Installed && o.State != provision.Delivered {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {"o relatório de entrega sai quando o computador volta com o agente"}}.Encode(), http.StatusSeeOther)
		return
	}
	v := reportView{pageBase: a.base(r, "Entrega de "+o.Hostname, "provisionamento"), Row: a.provisionRow(o), Delivered: o.State == provision.Delivered && o.Delivery != nil, MaxNote: provision.MaxDeliveryNote}
	if v.Delivered {
		v.D, v.When = *o.Delivery, a.stamp(o.Delivery.At)
	} else {
		all, err := a.equipByID(ctx)
		if err != nil {
			a.internalError(w, r, "ler os computadores", err)
			return
		}
		e, found := all[o.NewMachineID]
		if !found {
			http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {errGone.Error()}}.Encode(), http.StatusSeeOther)
			return
		}
		if v.D, err = a.conformity(ctx, o, e); err != nil {
			a.internalError(w, r, "conferir o computador", err)
			return
		}
		v.When = a.stamp(a.now())
		b, err := a.store.ProvisionPlaybook(ctx)
		if err != nil {
			a.internalError(w, r, "ler o roteiro", err)
			return
		}
		v.Steps, v.CanTick, v.TickBack = a.stepGroups(o, b), v.Support, "entrega"
		v.D.Terms = a.termsText(b.Terms, o, v.D, o.Person, a.now())
		assets, err := a.assetMap(ctx)
		if err != nil {
			a.internalError(w, r, "ler o patrimônio", err)
			return
		}
		v.Units, v.Places = assetNames(assets)
	}
	for _, i := range v.D.Items {
		class := map[string]string{provision.Pass: "ok", provision.Pending: "atencao"}[i.Result]
		v.Rows = append(v.Rows, reportItem{i.Label, provision.ResultLabel(i.Result), class, i.Text})
	}
	for _, t := range v.D.Steps {
		v.Done = append(v.Done, stepRow{Step: t.Step, Done: true, Who: t.By + ", " + a.stamp(t.At)})
	}
	v.Pending = v.D.PendingItems()
	v.Facts = params(paramRow{Label: "Nome na rede", Value: v.D.Name, Mono: true}, paramRow{Label: "Tombo", Value: o.Tombo, Mono: true}, paramRow{Label: "Número de série", Value: o.Serial, Mono: true},
		paramRow{Label: "Modelo", Value: v.D.Model}, paramRow{Label: "Sistema", Value: v.D.System}, paramRow{Label: "Imagem", Value: o.ImageName}, paramRow{Label: "Agente do patchd", Value: v.D.Agent}, paramRow{Label: "Antes", Value: o.Previous})
	if v.D.Replaced != "" {
		text := v.D.Replaced
		if v.Delivered {
			text += " (" + provision.OldLabel(v.D.Old) + ")"
		}
		v.Facts = append(v.Facts, paramRow{Label: "No lugar do", Value: text})
	}
	v.Target = params(paramRow{Label: "Setor", Value: o.Unit}, paramRow{Label: "Sala", Value: texto.PlaceName(o.Room)}, paramRow{Label: "Prédio", Value: texto.PlaceName(o.Building)}, paramRow{Label: "Quem vai usar", Value: o.Person},
		paramRow{Label: "Chamado", Value: o.Ticket}, paramRow{Label: "Motivo", Value: o.Reason}, paramRow{Label: "Observação", Value: v.D.Note})
	step := func(label string, at *time.Time, by string) paramRow {
		if at == nil {
			return paramRow{}
		}
		return paramRow{Label: label, Value: a.stamp(*at) + map[bool]string{true: ", por " + by}[by != ""]}
	}
	v.Path = params(step("Ficha aberta", &o.CreatedAt, o.CreatedBy), step("Formatação autorizada", o.AuthorizedAt, o.AuthorizedBy), step("Voltou formatado", o.InstalledAt, ""))
	status := http.StatusOK
	if problem != "" {
		v.Error, status = "Nada foi gravado: "+problem+".", http.StatusUnprocessableEntity
	} else if r.URL.Query().Get("feito") == "passos" {
		v.Flash = "Roteiro gravado."
	} else if v.Delivered && r.URL.Query().Get("feito") == "entregue" {
		v.Flash = "Entrega registrada. O relatório fica guardado como está."
	}
	a.render(w, r, status, "provisionamento-entrega", v)
}

var errGone = errors.New("o registro que voltou não está mais no parque")

// provisionDeliverAction: POST /painel/provisionamento/{id}/entregar.
func (a *api) provisionDeliverAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	f := r.PostFormValue
	if o.State != provision.Installed {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {"a ficha não está pronta para entregar"}}.Encode(), http.StatusSeeOther)
		return
	}
	o.Unit, o.Room, o.Building, o.Person = f("setor"), f("sala"), f("predio"), f("pessoa")
	o.Normalize()
	to, note := provision.Line(f("recebeu")), protocol.CleanText(f("observacao"))
	problem := ""
	if err := errors.Join(provision.CheckDelivery(to, note), o.CheckPlace()); err != nil {
		problem = strings.ReplaceAll(err.Error(), "\n", "; ")
	}
	seen := 0
	if f("ciente") == "sim" {
		seen = math.MaxInt // viu tudo o que a página mostrou
	}
	if problem == "" {
		detail, refusal, err := a.deliverOrder(r.Context(), o, delivered{To: to, Note: note, By: s.Username, Old: f("antigo"), Seen: seen})
		if err != nil {
			a.internalError(w, r, "registrar a entrega", err)
			return
		}
		if problem = refusal; problem == "" {
			a.audit(r, s, "provisionamento.entregar", o.NewMachineID, detail)
		}
	}
	if problem != "" {
		a.reportPage(w, r, o, problem)
		return
	}
	http.Redirect(w, r, reportPath(o.ID)+"?feito=entregue", http.StatusSeeOther)
}

// delivered é o que a pessoa disse ao entregar.
type delivered struct {
	To, Note, By string
	Old          string // o que foi feito do computador antigo, na troca
	Seen         int    // quantos itens sem estar conformes ela viu; com mais do que isso, ela vê de novo
}

// deliverOrder confere o computador outra vez e registra a entrega.
func (a *api) deliverOrder(ctx context.Context, o provision.Order, x delivered) (detail, refusal string, err error) {
	if err := provision.CheckDelivery(x.To, x.Note); err != nil {
		return "", err.Error(), nil
	}
	all, err := a.equipByID(ctx)
	if err != nil {
		return "", "", err
	}
	e, found := all[o.NewMachineID]
	if !found {
		return "", errGone.Error(), nil
	}
	d, err := a.conformity(ctx, o, e)
	if err != nil {
		return "", "", err
	}
	n := d.PendingItems()
	if n > x.Seen {
		return "", "há itens que não estão conformes: veja quais são e confirme que a entrega sai assim mesmo", nil
	}
	d.At, d.By, d.To, d.Note = a.now().UTC().Truncate(time.Microsecond), x.By, x.To, x.Note
	if o.Replaces != "" && slices.Contains([]string{provision.OldTaken, provision.OldStays, provision.OldLater}, x.Old) {
		d.Old = x.Old
	}
	b, err := a.store.ProvisionPlaybook(ctx)
	if err != nil {
		return "", "", err
	}
	d.Terms = a.termsText(b.Terms, o, d, d.To, d.At)
	ok, err := a.store.DeliverProvisionOrder(ctx, o, d)
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "a ficha não está pronta para entregar", nil
	}
	a.dropMedia(ctx, o.ID) // entregue, o pen drive não serve mais: esquecido na gaveta, não registra ninguém
	detail = fmt.Sprintf("%s · recebeu %s · %d item(ns) sem estar conforme(s)", provisionAudit(o), x.To, n)
	if d.Replaced != "" {
		detail += " · no lugar do " + d.Replaced + ", " + provision.OldLabel(d.Old)
	}
	return texto.Clip(detail, 900), "", nil
}

func init() {
	template.Must(pages.New("provisionamento-entrega").Parse(`{{template "topo" .}}<div class="visita folha-f entrega">
<p class="so-tela"><a href="{{.Row.Href}}">← Ficha nº {{.Row.ID}}</a></p>
<h1>Entrega de computador</h1>
<p class="muted">Ficha nº {{.Row.ID}} · {{if .Delivered}}entregue em {{.When}} por {{.D.By}}, a {{.D.To}}{{else}}conferido em {{.When}}, ainda não entregue{{end}} <span class="so-tela">· para o papel: Ctrl+P (⌘P no Mac)</span></p>
{{if .Pending}}<p class="aviso atencao"><b>{{.Pending}} {{if eq .Pending 1}}item não está conforme{{else}}itens não estão conformes{{end}}.</b> {{if .Delivered}}Foi entregue assim, e a pessoa que entregou sabia.{{else}}Resolva antes de entregar, ou registre que a entrega sai assim mesmo.{{end}}</p>{{else}}<p class="aviso ok"><b>Tudo conforme.</b></p>{{end}}
<div class="grade2"><div class="card"><h2>Equipamento</h2><dl class="dados">{{range .Facts}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl></div>
<div class="card"><h2>Destino</h2>{{if .Target}}<dl class="dados">{{range .Target}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>{{else}}<p class="muted">Não informado.</p>{{end}}</div></div>
<div class="card"><h2>Conferência</h2><div class="tabela"><table><thead><tr><th>O que</th><th>Resultado</th><th>O que se viu</th></tr></thead><tbody>
{{range .Rows}}<tr><td>{{.Label}}</td><td class="nowrap"><span class="nivel-pill {{.Class}}">{{.Result}}</span></td><td class="col-texto">{{if .Text}}{{.Text}}{{else}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div></div>
<div class="card"><h2>O caminho</h2><dl class="dados">{{range .Path}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}{{if .Delivered}}<dt>Entregue</dt><dd>{{.When}}, por {{.D.By}}, a {{.D.To}}</dd>{{end}}</dl></div>
{{if .Done}}<div class="card{{if and .Steps .CanTick}} so-papel{{end}}"><h2>Roteiro da casa</h2><dl class="dados">{{range .Done}}<dt>{{.Step}}</dt><dd>{{.Who}}</dd>{{end}}</dl></div>{{end}}
{{if and .Steps .CanTick}}<div class="so-tela">{{template "prov-roteiro" .}}</div>{{end}}
{{with .D.Terms}}<div class="card" id="termo"><h2>Termo de responsabilidade</h2><p class="help-texto">{{.}}</p></div>{{end}}
<div class="assinaturas"><p>Entregue por<span>{{if .Delivered}}{{.D.By}}{{end}}</span></p><p>Recebido por<span>{{if .Delivered}}{{.D.To}}{{end}}</span></p><p>Data<span></span></p></div>
{{if .D.Lost}}<div class="card"><h2>{{if .D.Replaced}}O antigo tinha, e este não tem{{else}}Ele tinha antes, e não tem agora{{end}} <span class="muted">({{len .D.Lost}})</span></h2><p class="muted">Confira com quem vai usar se algum ainda é preciso.</p><ul class="programas-f">{{range .D.Lost}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if .D.Redo}}<div class="card" id="refazer"><h2>Para refazer com a pessoa <span class="muted">({{len .D.Redo}})</span></h2><p class="muted">O que o último diagnóstico viu no computador de antes, e não viu neste.</p><ul class="programas-f">{{range .D.Redo}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if and .Support (not .Delivered)}}<div class="card so-tela"><h2>Registrar a entrega</h2><form class="formulario" method="post" action="{{.Row.Href}}/entregar">
<div class="campo"><label for="en-recebeu">Quem recebeu</label><input type="text" id="en-recebeu" name="recebeu" minlength="3" maxlength="120" required autocomplete="off" value="{{.Row.Person}}"></div>
<div class="campo"><label for="en-setor">Setor</label><input type="text" id="en-setor" name="setor" list="en-setores" maxlength="200" value="{{.Row.Unit}}"><datalist id="en-setores">{{range .Units}}<option value="{{.}}"></option>{{end}}</datalist></div>
<div class="campo"><label for="en-sala">Sala</label><input type="text" id="en-sala" name="sala" maxlength="200" value="{{.Row.Room}}"></div>
<div class="campo"><label for="en-predio">Prédio</label><input type="text" id="en-predio" name="predio" list="en-predios" maxlength="200" value="{{.Row.Building}}"><datalist id="en-predios">{{range .Places}}<option value="{{.}}"></option>{{end}}</datalist></div>
<div class="campo"><label for="en-pessoa">Quem vai usar</label><input type="text" id="en-pessoa" name="pessoa" maxlength="120" value="{{.Row.Person}}"></div>
{{if .D.Replaced}}<div class="campo"><label for="en-antigo">E o computador antigo ({{.D.Replaced}})?</label><select id="en-antigo" name="antigo" required><option value="">Escolha</option><option value="recolhido">Foi recolhido</option><option value="depois">Falta recolher</option><option value="fica">Continua em uso, de propósito</option></select></div>{{end}}
<div class="campo"><label for="en-obs">Observação</label><textarea id="en-obs" name="observacao" rows="2" maxlength="{{.MaxNote}}" placeholder="Ex.: vai com o monitor de tombo 41201; falta o leitor de cartão."></textarea></div>
{{if .Pending}}<p><label><input type="checkbox" name="ciente" value="sim" required> Vi o que não está conforme, e a entrega sai assim mesmo</label></p>{{end}}
<p class="acoes"><button type="submit">Registrar a entrega</button></p></form><p class="muted">O relatório fica guardado como está agora. O que o computador virar depois não o muda.</p></div>{{end}}</div>
{{template "fim"}}`))
}
