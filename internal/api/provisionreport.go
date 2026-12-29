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
	d.Name, d.System, d.Model, d.Agent = cmp.Or(e.Name, short(e.ID)), strings.TrimSpace(inv.OS.Name+" "+inv.OS.Version), texto.Model(e.Manufacturer, e.Model), e.Agent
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
	if err := a.biosItems(ctx, e.ID, inv, add); err != nil {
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
	image, err := a.orderImage(ctx, o)
	if err != nil {
		return err
	}
	switch {
	case inv.OS.Family != image.OS:
		add("Sistema", provision.Pending, system+"; a imagem da ficha é "+osLabel(image.OS))
	case !image.Matches(inv.OS.Family, inv.OS.ID, inv.OS.Name, inv.OS.Version):
		p, _ := provision.ProductOf(image.Product)
		add("Sistema", provision.Pending, system+"; a imagem da ficha é "+strings.TrimSpace(p.Label+" "+image.Version))
	case image.OS == provision.Windows && image.Edition != "" && !strings.Contains(strings.ToLower(inv.OS.Name), strings.ToLower(image.Edition)):
		add("Sistema", provision.Pending, system+"; a imagem da ficha é "+image.Edition)
	default:
		add("Sistema", provision.Pass, system)
	}
	return nil
}

// domainItem: o computador está no domínio que a imagem pede. Quem sabe é o último diagnóstico dele.
func (a *api) domainItem(ctx context.Context, o provision.Order, id string, add func(string, string, string)) error {
	image, err := a.orderImage(ctx, o)
	if err != nil || image.Answer.Domain == "" {
		return err
	}
	const label = "Domínio"
	want := image.Answer.Domain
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
	switch {
	case bad > 0:
	case good == 0:
		add("Segurança", provision.NotSeen, "o agente não soube dizer nada das defesas deste computador")
	default:
		add("Segurança", provision.Pass, count(good, "conferência em ordem", "conferências em ordem"))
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
	Open      []reportItem // o que falta, com o atalho para resolver
	CanBIOS   bool         // dá para aplicar o padrão da BIOS daqui
	Good      []reportItem // o que está conforme
	Trail     []pathStep
	Linux     bool
	Form      deliveryForm // o que a pessoa escreveu, de volta quando algo é recusado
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

type reportItem struct {
	Label, Result, Class, Text, Href, Link string
	Post                                   string // o botão que resolve aqui mesmo, em vez do atalho
	Both                                   bool   // com Post: o atalho também, para o que o botão não resolve
}

// deliveryForm: os campos da entrega que não são da ficha.
type deliveryForm struct{ To, Note, Old string }

// reportFix: onde se resolve cada item da conferência. Vazio: não há uma página para isso, ou quem olha não a abre.
func reportFix(label, machine string, admin bool) (href, link string) {
	group, _, _ := strings.Cut(label, ":")
	switch group {
	case "Domínio":
		return machinePath(machine) + "?aba=diagnostico", "Fazer o diagnóstico"
	case "BIOS", "Versão da BIOS":
		return machinePath(machine) + "?aba=bios", "Ver a BIOS"
	case "Atualizações":
		return machinePath(machine) + "?aba=pendencias", "Ver as pendências"
	case "Segurança":
		return machinePath(machine) + "?aba=seguranca", "Ver a segurança"
	case "Programas do setor":
		if admin {
			return "/painel/padronizacao", "Ver a Padronização"
		}
		return machinePath(machine) + "?aba=software", "Ver os programas"
	case "Roteiro da casa":
		return "#roteiro", "Marcar os passos"
	}
	return machinePath(machine), "Abrir o computador"
}

// provisionReportPage: GET /painel/provisionamento/{id}/entrega.
func (a *api) provisionReportPage(w http.ResponseWriter, r *http.Request) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	a.reportPage(w, r, o, "", deliveryForm{To: o.Person})
}

func (a *api) reportPage(w http.ResponseWriter, r *http.Request, o provision.Order, problem string, form deliveryForm) {
	ctx := r.Context()
	if o.State != provision.Installed && o.State != provision.Delivered {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {"o relatório de entrega sai quando o computador volta com o agente"}}.Encode(), http.StatusSeeOther)
		return
	}
	v := reportView{pageBase: a.base(r, "Entrega de "+o.Hostname, "provisionamento"), Row: a.provisionRow(o), Delivered: o.State == provision.Delivered && o.Delivery != nil, MaxNote: provision.MaxDeliveryNote,
		Form: form, Trail: a.orderPath(o), Linux: o.ImageOS == provision.Linux}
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
		if v.CanBIOS, err = a.biosFixable(ctx, o.NewMachineID); err != nil {
			a.internalError(w, r, "conferir a BIOS", err)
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
		x := reportItem{Label: i.Label, Result: provision.ResultLabel(i.Result), Class: map[string]string{provision.Pending: "atencao"}[i.Result], Text: i.Text}
		if i.Result == provision.Pass {
			v.Good = append(v.Good, x)
			continue
		}
		if !v.Delivered && v.Support {
			x.Href, x.Link = reportFix(i.Label, o.NewMachineID, v.Admin)
			if i.Label == "BIOS" && v.Admin && v.CanBIOS {
				x.Post = provisionPath(o.ID) + "/bios"
			}
			if i.Label == "BIOS" {
				pw, err := a.orderPasswordView(ctx, o)
				if err != nil {
					a.internalError(w, r, "ler a senha da ficha", err)
					return
				}
				if pw != nil && !pw.Maybe && pw.Button != "" && pw.Class == "atencao" {
					x.Href, x.Link, x.Both = provisionPath(o.ID)+"#senha-bios", "Senha da BIOS", true
				}
			}
		}
		v.Open = append(v.Open, x)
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
	} else if why := r.URL.Query().Get("erro"); why != "" {
		v.Error = "Nada mudou: " + texto.Clip(provision.Line(why), 400) + "."
	} else if r.URL.Query().Get("feito") == "passos" {
		v.Flash = "Roteiro gravado."
	} else if r.URL.Query().Get("feito") == "bios" && !v.Delivered {
		v.Flash = "O ajuste da BIOS foi pedido. O computador o grava no próximo contato, e ele vale depois de reiniciar."
	} else if r.URL.Query().Get("feito") == "bios-senha" && !v.Delivered {
		v.Flash = "A senha da BIOS agora está na guarda deste registro. Não havia mais o que mudar nela."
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
		a.reportPage(w, r, o, problem, deliveryForm{to, note, f("antigo")})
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
	template.Must(pages.New("provisionamento-entrega").Parse(`{{template "topo" .}}<div class="pv-area visita folha-f entrega">
<div class="so-tela">{{template "pv-abas" (abasProvisionamento "inicio")}}</div>
<header class="pv-cab">{{template "pv-sistema" .Linux}}<div class="maq-id"><h1>Entrega de computador <span class="pv-de">{{.D.Name}}</span></h1>
<p class="muted">Ficha nº {{.Row.ID}} · {{if .Delivered}}entregue em {{.When}} por {{.D.By}}, a {{.D.To}}{{else}}conferido em {{.When}}, ainda não entregue{{end}}</p></div><div class="maq-acoes so-tela"><a class="btn" href="{{.Row.Href}}">Voltar à ficha</a>{{if and .Support (not .Delivered)}}<a class="btn" href="#registrar">Ir para o registro</a>{{end}}</div></header>
<div class="so-tela">{{template "pv-trilha" .Trail}}</div>
<div class="pv-duas"><div class="pv-principal-col">
<div class="card{{if not .Delivered}} pv-agora{{if .Pending}} pv-atencao{{end}}{{end}}" id="conferencia">{{if not .Delivered}}<p class="pv-vez so-tela">{{if .Pending}}Antes de entregar{{else}}Pode entregar{{end}}</p>{{end}}<div class="pv-titulo"><h2>{{if .Pending}}{{.Pending}} {{if eq .Pending 1}}item não está conforme{{else}}itens não estão conformes{{end}}{{else}}Tudo conforme{{end}}</h2></div>
{{if .Pending}}<p class="muted">{{if .Delivered}}Foi entregue assim, e a pessoa que entregou sabia.{{else}}Resolva antes de entregar, ou registre que a entrega sai assim mesmo.{{end}}</p>{{end}}
{{if .Open}}<ul class="pv-checks pv-falta">{{range .Open}}<li class="n-{{if .Class}}{{.Class}}{{else}}nada{{end}}">{{template "pv-nivel" "atencao"}}<span><b>{{.Label}}</b> <span class="nivel-pill {{.Class}}">{{.Result}}</span>{{if .Text}}<span class="pv-texto">{{.Text}}</span>{{end}}</span><div class="so-tela pv-acertar">{{if .Post}}<form method="post" action="{{.Post}}"><input type="hidden" name="acao" value="padrao"><button class="sec" type="submit">Aplicar o padrão</button></form>{{end}}{{if and .Href (or .Both (not .Post))}}<a class="btn sec" href="{{.Href}}">{{.Link}}</a>{{end}}</div></li>{{end}}</ul>{{end}}
{{if .Good}}<h3 class="pv-conformes">{{len .Good}} {{if eq (len .Good) 1}}conforme{{else}}conformes{{end}}</h3><ul class="pv-checks pv-bons">{{range .Good}}<li>{{template "pv-nivel" "ok"}}<span><b>{{.Label}}</b> {{if .Text}}{{.Text}}{{end}}</span></li>{{end}}</ul>{{end}}</div>
{{if .Done}}<div class="card{{if and .Steps .CanTick}} so-papel{{end}}"><h2>Roteiro da casa</h2><dl class="dados">{{range .Done}}<dt>{{.Step}}</dt><dd>{{.Who}}</dd>{{end}}</dl></div>{{end}}
{{if and .Steps .CanTick}}<div class="so-tela">{{template "prov-roteiro" .}}</div>{{end}}
{{if .D.Redo}}<div class="card pv-depois" id="refazer"><h2>Para refazer com a pessoa <span class="muted">({{len .D.Redo}})</span></h2><p class="muted">O que o último diagnóstico viu no computador de antes, e não viu neste.</p><ul class="programas-f">{{range .D.Redo}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{if .D.Lost}}<div class="card pv-depois"><h2>{{if .D.Replaced}}O antigo tinha, e este não tem{{else}}Ele tinha antes, e não tem agora{{end}} <span class="muted">({{len .D.Lost}})</span></h2><p class="muted">Confira com quem vai usar se algum ainda é preciso.</p><ul class="programas-f">{{range .D.Lost}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{with .D.Terms}}<div class="card" id="termo"><h2>Termo de responsabilidade</h2><p class="help-texto">{{.}}</p></div>{{end}}
<div class="assinaturas"><p>Entregue por<span>{{if .Delivered}}{{.D.By}}{{end}}</span></p><p>Recebido por<span>{{if .Delivered}}{{.D.To}}{{end}}</span></p><p>Data<span></span></p></div>
{{if and .Support (not .Delivered)}}<div class="card so-tela" id="registrar"><h2>Registrar a entrega</h2><form class="formulario pv-ficha" method="post" action="{{.Row.Href}}/entregar">
<div class="campo"><label for="en-recebeu">Quem recebeu</label><input type="text" id="en-recebeu" name="recebeu" minlength="3" maxlength="120" required autocomplete="off" value="{{.Form.To}}"></div>
<div class="pv-campos"><div class="campo"><label for="en-pessoa">Quem vai usar</label><input type="text" id="en-pessoa" name="pessoa" maxlength="120" value="{{.Row.Person}}"></div>
<div class="campo"><label for="en-setor">Setor</label><input type="text" id="en-setor" name="setor" list="en-setores" maxlength="200" value="{{.Row.Unit}}"><datalist id="en-setores">{{range .Units}}<option value="{{.}}"></option>{{end}}</datalist></div>
<div class="campo"><label for="en-sala">Sala</label><input type="text" id="en-sala" name="sala" maxlength="200" value="{{.Row.Room}}"></div>
<div class="campo"><label for="en-predio">Prédio</label><input type="text" id="en-predio" name="predio" list="en-predios" maxlength="200" value="{{.Row.Building}}"><datalist id="en-predios">{{range .Places}}<option value="{{.}}"></option>{{end}}</datalist></div></div>
{{if .D.Replaced}}{{$old := .Form.Old}}<fieldset class="escolhas"><legend>E o computador antigo ({{.D.Replaced}})?</legend><label class="opcao"><input type="radio" name="antigo" value="recolhido" required{{if eq $old "recolhido"}} checked{{end}}><span>Foi recolhido</span></label><label class="opcao"><input type="radio" name="antigo" value="depois"{{if eq $old "depois"}} checked{{end}}><span>Falta recolher</span></label><label class="opcao"><input type="radio" name="antigo" value="fica"{{if eq $old "fica"}} checked{{end}}><span>Continua em uso, de propósito</span></label></fieldset>{{end}}
<div class="campo"><label for="en-obs">Observação</label><textarea id="en-obs" name="observacao" rows="2" maxlength="{{.MaxNote}}" placeholder="Ex.: vai com o monitor de tombo 41201; falta o leitor de cartão.">{{.Form.Note}}</textarea></div>
{{if .Pending}}<p><label><input type="checkbox" name="ciente" value="sim" required> Vi o que não está conforme, e a entrega sai assim mesmo</label></p>{{end}}
<p class="acoes"><button type="submit">Registrar a entrega</button></p><p class="muted">O relatório fica guardado como está agora. O que o computador virar depois não o muda.</p></form></div>{{end}}
</div><aside class="pv-lado" aria-label="O computador e o destino"><div class="card"><h2>Equipamento</h2><dl class="dados">{{range .Facts}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl></div>
<div class="card"><h2>Destino</h2>{{if .Target}}<dl class="dados">{{range .Target}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>{{else}}<p class="muted">Não informado.</p>{{end}}</div>
<div class="card so-papel"><h2>O caminho</h2><dl class="dados">{{range .Path}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}{{if .Delivered}}<dt>Entregue</dt><dd>{{.When}}, por {{.D.By}}, a {{.D.To}}</dd>{{end}}</dl></div>
<div class="card so-tela pv-papel"><h2>No papel</h2><p class="muted">Esta página já sai pronta em A4, {{if .D.Terms}}com o termo e o{{else}}com o{{end}} lugar das assinaturas: Ctrl+P, ou ⌘P no Mac.</p></div></aside></div></div>
{{template "fim"}}`))
}
