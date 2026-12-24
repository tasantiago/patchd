package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/tpinstall"
	"github.com/tasantiago/patchd/internal/window"
)

// A entrega automática do que foi aprovado (docs/entrega-automatica.md): aprovar já manda. No contato seguinte de cada computador que
// precisa, o servidor cria o job e o entrega na mesma resposta (internal/delivery). Aqui ficam os parâmetros, a escolha na hora de aprovar e
// o que as telas contam do andamento.

// Os parâmetros: delivery.ModeContact, ModeWindow ou ModeManual.
const (
	DeliveryKey        = "PATCHD_ENTREGA"            // as estações
	DeliveryServersKey = "PATCHD_ENTREGA_SERVIDORES" // os servidores
)

// WithDelivery liga a entrega automática, com o motor das campanhas.
func WithDelivery(e *campaign.Engine) Option {
	return func(a *api) {
		a.delivery = &delivery.Service{Store: a.store, Engine: e, Mode: a.deliveryModes, Now: func() time.Time { return a.now() },
			Detail: func(ctx context.Context, id string) (protocol.ComplianceDetail, bool, error) {
				if a.compliance == nil {
					return protocol.ComplianceDetail{}, false, nil
				}
				return a.compliance.Detail(ctx, id)
			},
			Window: func(ctx context.Context, id string) (window.Window, bool, error) {
				_, w, ok, err := a.machineWindow(ctx, id)
				return w, ok, err
			}}
	}
}

// deliveryModes: quando entregar às estações e aos servidores.
func (a *api) deliveryModes() (desktops, servers string) {
	if a.params == nil {
		return delivery.ModeManual, delivery.ModeManual
	}
	return cmp.Or(a.params.Value(DeliveryKey), delivery.ModeManual), cmp.Or(a.params.Value(DeliveryServersKey), delivery.ModeManual)
}

// deliveryOn: há a quem entregar sozinho.
func (a *api) deliveryOn() bool {
	desktops, servers := a.deliveryModes()
	return a.delivery != nil && (desktops != delivery.ModeManual || servers != delivery.ModeManual)
}

// deliverNow: a aprovação feita agora é entregue sozinha? Vale o parâmetro, a não ser que o formulário tenha perguntado.
func (a *api) deliverNow(r *http.Request) *time.Time {
	if !a.deliveryOn() || r != nil && r.PostFormValue("entrega") == "perguntou" && r.PostFormValue("entregar") != "1" {
		return nil
	}
	now := a.now()
	return &now
}

// deliverApproved cria, no contato do computador, o job do que foi aprovado: ele sai na mesma resposta. Uma falha não derruba o contato.
func (a *api) deliverApproved(r *http.Request, id string, again bool) {
	if a.delivery == nil {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	if err := a.delivery.Contact(ctx, id, again, func(rec jobs.Record, what string) {
		a.logger.Info("entrega automática: job criado", "machine_id", id, "job_id", rec.ID, "type", rec.Type, "leva", what, "request_id", RequestID(r.Context()))
		a.auditAs(r, store.DeliveryAuthor, "agente", "entrega.automatica", id, fmt.Sprintf("job %d · %s · %s", rec.ID, typeLabel(rec.Type), clipList(what, 200)))
	}); err != nil && !errors.Is(err, context.Canceled) {
		a.logger.Error("entrega automática", "machine_id", id, "error", err, "request_id", RequestID(r.Context()))
	}
}

func clipList(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}

// --- As telas -----------------------------------------------------------------------

var deliveryModeText = map[string]string{delivery.ModeContact: "no próximo contato de cada uma", delivery.ModeWindow: "na janela de manutenção do prédio", delivery.ModeManual: "só quando alguém pede"}

// deliveryText diz para onde vai o que é entregue sozinho: "nas estações, no próximo contato de cada uma; nos servidores, na janela…".
func (a *api) deliveryText() string {
	desktops, servers := a.deliveryModes()
	return "nas estações, " + deliveryModeText[desktops] + "; nos servidores, " + strings.Replace(deliveryModeText[servers], "uma", "um", 1)
}

// macDelivery: quando vai aos Macs o que é aprovado para eles: "no próximo contato de cada um". "": só quando alguém pede.
func (a *api) macDelivery() string {
	desktops, _ := a.deliveryModes()
	if !a.deliveryOn() || desktops == delivery.ModeManual {
		return ""
	}
	return strings.Replace(deliveryModeText[desktops], "uma", "um", 1)
}

// deliverMark completa a linha da auditoria de uma aprovação: ela também mandou instalar.
func deliverMark(deliver *time.Time) string {
	if deliver == nil {
		return ""
	}
	return " · vai sozinha"
}

// deliverChoice: a pergunta no formulário de aprovar. nil: a entrega está desligada, e nada é perguntado.
type deliverChoice struct{ Text string }

func (a *api) deliverChoice() *deliverChoice {
	if !a.deliveryOn() {
		return nil
	}
	return &deliverChoice{Text: a.deliveryText()}
}

type deliveryRow struct{ Label, Class, Text, Href string }

// deliveryView: a entrega de uma aprovação, na página dela.
type deliveryView struct {
	On, Off                        bool // Off: o parâmetro está em "só quando alguém pede"
	Since, Text, Held              string
	Whole                          string // "KB5127648, com 30 CVEs aprovadas": os botões valem para a correção inteira
	Waiting, Running, Done, Failed int
	CanStart, CanStop, CanResume   bool
	rows                           map[string]deliveryRow // por computador
}

// Row: a situação de um computador.
func (v *deliveryView) Row(id string) *deliveryRow {
	if v == nil {
		return nil
	}
	if r, ok := v.rows[id]; ok {
		return &r
	}
	return nil
}

const deliveryPageJobs = 5000 // os pedidos mais novos que a página da correção olha

// sameFix: as aprovações da mesma correção do item. No Windows e no Mac, uma só fecha muitas CVEs, e a entrega é dela inteira.
func (a *api) sameFix(ctx context.Context, id, fixed string) ([]store.PatchApproval, error) {
	l, err := a.store.PatchApprovals(ctx)
	name := delivery.FixName(id, fixed)
	return slices.DeleteFunc(l, func(x store.PatchApproval) bool { return delivery.FixName(x.Item, x.FixedIn) != name }), err
}

// deliveryOf monta o andamento da entrega da correção de um item: a aprovada por ele, ou por outra CVE que ela fecha.
func (a *api) deliveryOf(ctx context.Context, p patchItem, admin bool) (*deliveryView, error) {
	if a.delivery == nil {
		return nil, nil
	}
	approved, err := a.sameFix(ctx, p.ID, p.FixedIn)
	if err != nil || len(approved) == 0 {
		return nil, err
	}
	var since time.Time
	var stop *store.DeliveryStop
	for _, x := range approved {
		if x.DeliverSince != nil {
			if since.IsZero() || x.DeliverSince.Before(since) {
				since = *x.DeliverSince
			}
			stop = cmp.Or(stop, x.Stop)
		}
	}
	v := &deliveryView{On: !since.IsZero(), Off: !a.deliveryOn(), Text: a.deliveryText(), rows: map[string]deliveryRow{}}
	if len(approved) > 1 || p.Approval == nil {
		v.Whole = fmt.Sprintf("%s, com %d %s", delivery.FixName(p.ID, p.FixedIn), len(approved), plural(len(approved), "CVE aprovada", "CVEs aprovadas"))
	}
	v.CanStart, v.CanStop = admin && !v.On && !v.Off, admin && v.On
	if !v.On {
		return v, nil
	}
	v.Since = a.stamp(since)
	if stop != nil {
		v.Held, v.CanResume = delivery.StopText(*stop), admin
	}
	list, err := a.store.FleetDeliveryJobs(ctx, delivery.TypeOf(p.ID, p.FixedIn), delivery.Mark(p.FixedIn), since, deliveryPageJobs)
	if err != nil {
		return nil, err
	}
	latest, covers := map[string]*store.DeliveryJob{}, func(keys []string) bool { return delivery.Covers(p.ID, p.FixedIn, keys) }
	results := delivery.Results(list)
	for i := range results {
		if j := &results[i]; latest[j.MachineID] == nil && covers(j.Keys) {
			latest[j.MachineID] = &j.DeliveryJob
		}
	}
	pending := map[string]bool{}
	for _, m := range p.Machines {
		pending[m.ID] = true
		r := a.deliveryRow(m.ID, delivery.SystemScope, latest[m.ID])
		if stop != nil && r.Class == "pendente" {
			r.Text = "alguém retomar a entrega" // "espera alguém retomar a entrega"
		}
		v.rows[m.ID] = r
		switch r.Class {
		case "entregue":
			v.Running++
		case "falhou":
			v.Failed++
		case "concluido":
			v.Done++
		default:
			v.Waiting++
		}
	}
	for id, j := range latest {
		if !pending[id] && j.State == jobs.StateDone {
			v.Done++
		}
	}
	return v, nil
}

// deliveryRow: a situação de um computador que ainda precisa: o job, ou por que nada saiu. O CSS é o dos estados dos jobs.
func (a *api) deliveryRow(id, scope string, j *store.DeliveryJob) deliveryRow {
	n, noted := a.delivery.Status(id, scope)
	next := ""
	if noted && n.Next.After(a.now()) {
		next = "; tenta de novo a partir de " + a.stamp(n.Next)
	}
	r := deliveryRow{Href: machinePath(id) + "?aba=tarefas"}
	if j == nil || jobs.Final(j.State) { // o que o computador diz vale mais do que o último pedido
		switch {
		case n.Restart:
			r.Label, r.Class, r.Text = "instalada", "concluido", "falta o computador reiniciar"
			return r
		case n.WithMac:
			r.Label, r.Class, r.Text = "com o Mac", "entregue", n.Why
			return r
		}
	}
	if j == nil {
		if noted && n.Why != "" {
			return deliveryRow{Label: "espera", Class: "adiado", Text: clipList(n.Why, 300) + next}
		}
		return deliveryRow{Label: "espera", Class: "pendente", Text: "vai no próximo contato"}
	}
	detail := func(label, class string) { r.Label, r.Class, r.Text = label, class, clipList(j.Detail, 300)+next }
	switch j.State {
	case jobs.StatePending:
		r.Label, r.Class, r.Text = "espera", "pendente", "vai no próximo contato"
		if j.NotBefore != nil {
			r.Text = "na janela, a partir de " + a.stamp(*j.NotBefore)
		}
	case jobs.StateDelivered:
		r.Label, r.Class, r.Text = "enviada", "entregue", a.stamp(*cmp.Or(j.DeliveredAt, &j.CreatedAt))
	case jobs.StateDone:
		r.Label, r.Class, r.Text = "instalada", "concluido", "falta a avaliação confirmar"+next
		if j.Type == jobs.TypeMacUpdate { // deu certo é o Mac ter aceitado a encomenda
			r.Label, r.Class, r.Text = "com o Mac", "entregue", "o andamento está na página dele"
		}
	case jobs.StatePostponed:
		detail("adiada", "adiado")
	case jobs.StateFailed, jobs.StateRejected:
		detail("não deu certo", "falhou")
	default:
		detail(stateLabel(j.State), "cancelado")
	}
	return r
}

// machineDelivery: o que a entrega diz deste computador, na aba Pendências. "": nada a dizer.
func (a *api) machineDelivery(ctx context.Context, d protocol.ComplianceDetail, approvals []store.PatchApproval) (text string, attention bool, err error) {
	if !a.deliveryOn() {
		return "", false, nil
	}
	var on, held []store.PatchApproval
	for _, ap := range approvals {
		switch {
		case ap.DeliverSince == nil:
		case ap.Stop != nil:
			held = append(held, ap)
		default:
			on = append(on, ap)
		}
	}
	n := len(store.ApprovedOnly(d.Items, on))
	if h := store.ApprovedOnly(d.Items, held); len(h) > 0 {
		defer func() {
			if err == nil {
				text = strings.TrimSpace(fmt.Sprintf("%s A entrega de %d %s parou sozinha, porque falhou em muitos computadores.", text, len(h), plural(len(h), "correção aprovada", "correções aprovadas")))
				attention = true
			}
		}()
	}
	if n == 0 {
		return "", false, nil
	}
	what := fmt.Sprintf("%d %s sozinha%s", n, plural(n, "correção aprovada vai", "correções aprovadas vão"), plural(n, "", "s"))
	l, err := a.store.DeliveryJobs(ctx, d.MachineID, delivery.SystemTypes, a.now().Add(-14*24*time.Hour), a.now())
	if err != nil {
		return "", false, err
	}
	if len(l) > 0 && !jobs.Final(l[0].State) {
		return fmt.Sprintf("%s: o job %d já está com o computador, ou esperando a hora dele.", what, l[0].ID), false, nil
	}
	note, ok := a.delivery.Status(d.MachineID, delivery.SystemScope)
	switch {
	case note.WithMac:
		return fmt.Sprintf("%d %s: %s.", n, plural(n, "correção aprovada", "correções aprovadas"), note.Why), false, nil
	case note.Restart:
		return fmt.Sprintf("%d %s, e falta o computador reiniciar.", n, plural(n, "correção aprovada já está instalada", "correções aprovadas já estão instaladas")), true, nil
	}
	if ok && note.Why != "" {
		text = what + ", mas por enquanto não: " + strings.TrimSuffix(note.Why, ".") + "."
		if note.Next.After(a.now()) {
			text += " Tenta de novo a partir de " + a.stamp(note.Next) + "."
		} else if note.Stop {
			text += " Não tenta mais sozinha: olhe o motivo e peça por aqui."
		}
		return text, true, nil
	}
	return what + ", " + a.deliveryText() + ".", false, nil
}

// --- Ligar, parar e retomar ---------------------------------------------------------

// patchDeliveryAction: POST /painel/patch/entrega. Liga, para ou retoma a entrega de uma correção; com todas=1, liga a de todas as aprovadas
// que ainda estão pendentes no parque, depois de conferir; com paradas, retoma juntas as que pararam pelo mesmo motivo.
func (a *api) patchDeliveryAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	switch {
	case r.PostFormValue("todas") == "1":
		a.deliverAllAction(w, r, s)
		return
	case r.PostFormValue("paradas") != "":
		a.resumeAction(w, r, s)
		return
	}
	id, fixed, ok := patchForm(r)
	if !ok || a.delivery == nil {
		http.Redirect(w, r, "/painel/patch", http.StatusSeeOther)
		return
	}
	back := patchItemPath(id, fixed)
	since, again, what := a.deliveryChange(r.PostFormValue("acao"))
	if what == "" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	list, err := a.sameFix(r.Context(), id, fixed)
	n := 0
	if err == nil {
		n, err = a.store.SetPatchDelivery(r.Context(), list, since, again)
	}
	if err != nil {
		a.internalError(w, r, "mudar a entrega", err)
		return
	}
	if n > 0 {
		if since == nil {
			a.dropDeliveries(r.Context(), delivery.SystemTypes, "")
		}
		a.delivery.Reset()
		a.logger.Info("entrega automática "+what, "item", id, "fixed_in", fixed, "username", s.Username, "request_id", RequestID(r.Context()))
		a.audit(r, s, "patch.entrega", id, "correção "+fixed+" · "+what)
	}
	http.Redirect(w, r, back+"&entrega="+what, http.StatusSeeOther)
}

// resumeAction retoma de uma vez as correções que pararam juntas, as que a faixa mostrou numa linha só.
func (a *api) resumeAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	patches, err := a.store.PatchApprovals(r.Context())
	if err != nil {
		a.internalError(w, r, "listar aprovações", err)
		return
	}
	var names []string
	for _, g := range delivery.Together(delivery.Stops(patches, nil)) {
		if labels := stopLabels(g); batchDigest(labels) == r.PostFormValue("paradas") {
			names = labels
		}
	}
	if a.delivery == nil || len(names) == 0 {
		http.Redirect(w, r, "/painel/patch?erro=paradas", http.StatusSeeOther)
		return
	}
	now := a.now()
	if _, err := a.store.SetPatchDelivery(r.Context(), ofFixes(patches, names), &now, true); err != nil {
		a.internalError(w, r, "retomar a entrega", err)
		return
	}
	a.delivery.Reset()
	what := clipList(strings.Join(names, ", "), 1000)
	a.logger.Info("entrega automática retomada", "atualizacoes", what, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "patch.entrega", "", what+" · retomada")
	http.Redirect(w, r, "/painel/patch?retomadas="+strconv.Itoa(len(names)), http.StatusSeeOther)
}

func stopLabels(list []delivery.Stopped) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.Label
	}
	return out
}

// ofFixes: as aprovações dessas correções que têm a entrega ligada.
func ofFixes(list []store.PatchApproval, names []string) []store.PatchApproval {
	return slices.DeleteFunc(list, func(x store.PatchApproval) bool {
		return x.DeliverSince == nil || !slices.Contains(names, delivery.FixName(x.Item, x.FixedIn))
	})
}

// deliveryChange: o que o botão pede. what vazio: nada.
func (a *api) deliveryChange(action string) (since *time.Time, again bool, what string) {
	now := a.now()
	switch action {
	case "ligar":
		return &now, false, "ligada"
	case "retomar":
		return &now, true, "retomada"
	case "parar":
		return nil, false, "parada"
	}
	return nil, false, ""
}

// deliveryFlash: a mensagem depois de ligar, parar ou retomar.
func deliveryFlash(what, where string) string {
	switch what {
	case "ligada":
		return "Entrega ligada: " + where + "."
	case "retomada":
		return "Entrega retomada: os computadores em que não deu certo tentam de novo, " + where + "."
	case "parada":
		return "Entrega parada: a correção continua aprovada, e vai quando alguém pedir. O que já está com os computadores segue até o fim."
	}
	return ""
}

// dropDeliveries cancela os jobs da entrega que esperam a janela: a aprovação mudou, e o próximo contato refaz com o que continua valendo.
func (a *api) dropDeliveries(ctx context.Context, types []string, app string) {
	if a.delivery == nil {
		return
	}
	if n, err := a.store.CancelDeliveryJobs(ctx, types, app, a.now()); err != nil {
		a.logger.Error("entrega automática: cancelar o que esperava a janela", "error", err)
	} else if n > 0 {
		a.logger.Info("entrega automática: jobs à espera da janela cancelados, a aprovação mudou", "jobs", n)
	}
	a.delivery.Reset()
}

// tpDeliveryAction: o mesmo, de um programa de terceiros numa versão.
func (a *api) tpDeliveryAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	app, ver := strings.TrimSpace(r.PostFormValue("app")), strings.TrimSpace(r.PostFormValue("version"))
	what, err := a.changeTPDelivery(r, s, app, ver, r.PostFormValue("acao"))
	if err != nil {
		a.internalError(w, r, "mudar a entrega", err)
		return
	}
	if what == "" {
		http.Redirect(w, r, "/painel/patch?aba=terceiros", http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, withParams(tpProgramPath(app), "entrega", what), http.StatusSeeOther)
}

// changeTPDelivery liga, para ou retoma a entrega de um programa numa versão; com "/macos" no identificador, a da aprovação só dos Macs.
// what vazio: o pedido não se entende.
func (a *api) changeTPDelivery(r *http.Request, s panel.Session, app, ver, action string) (what string, err error) {
	since, again, what := a.deliveryChange(action)
	if app == "" || ver == "" || len(app) > 64 || len(ver) > 64 || a.delivery == nil || what == "" {
		return "", nil
	}
	ok, err := a.store.SetThirdPartyDelivery(r.Context(), app, ver, since, again)
	if err != nil || !ok {
		return what, err
	}
	if since == nil {
		base, _ := tpinstall.MacOnly(app)
		a.dropDeliveries(r.Context(), delivery.AppTypes, base)
	}
	a.delivery.Reset()
	a.logger.Info("entrega automática "+what, "app", app, "version", ver, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "terceiros.entrega", app, ver+" · "+what)
	return what, nil
}

// --- Na conferência de uma campanha -------------------------------------------------

// aheadView: o que a campanha levaria e já vai sozinho.
type aheadView struct {
	N           int
	Names, Text string // quais, e quando vão
}

func (a *api) aheadView(ctx context.Context, c campaign.Campaign) (*aheadView, error) {
	l, err := a.ahead(ctx, c)
	if err != nil || len(l.Names) == 0 {
		return nil, err
	}
	return &aheadView{N: len(l.Names), Names: joinMore(l.Names, 6), Text: a.deliveryText()}, nil
}

func joinMore(l []string, n int) string {
	if len(l) <= n {
		return strings.Join(l, ", ")
	}
	return strings.Join(l[:n], ", ") + fmt.Sprintf(" e mais %d", len(l)-n)
}

// ahead: das aprovações do sistema, só as que alguém do parque ainda precisa; as antigas, já instaladas em todos, não dizem nada.
func (a *api) ahead(ctx context.Context, c campaign.Campaign) (delivery.Lead, error) {
	if !a.deliveryOn() {
		return delivery.Lead{}, nil
	}
	if c.Type == campaign.TypeThirdPartyAll || c.Type == jobs.TypeThirdParty {
		apps, err := a.store.ThirdPartyApprovals(ctx)
		return delivery.Ahead(c, nil, apps), err
	}
	patches, err := a.store.PatchApprovals(ctx)
	l := delivery.Ahead(c, patches, nil)
	if err != nil || len(l.Names) == 0 || a.compliance == nil {
		return l, err
	}
	items, err := a.fleetItems(ctx)
	if err != nil { // sem a avaliação do parque, avisa por todas: não é motivo para impedir a campanha
		a.logger.Warn("campanha: o que ainda está pendente no parque", "error", err)
		return l, nil
	}
	patches = nil
	for _, p := range items {
		if p.Approval != nil {
			patches = append(patches, *p.Approval)
		}
	}
	return delivery.Ahead(c, patches, nil), nil
}

// stopAhead para a entrega do que a campanha levaria: daqui em diante, só ela leva, ou quem pedir. Devolve quantas atualizações pararam.
func (a *api) stopAhead(r *http.Request, s panel.Session, c campaign.Campaign) (int, error) {
	l, err := a.ahead(r.Context(), c)
	if err != nil || len(l.Names) == 0 {
		return 0, err
	}
	event := "terceiros.entrega"
	if len(l.Patches) > 0 {
		event = "patch.entrega"
		var names []string
		for _, x := range l.Patches {
			names = append(names, delivery.FixName(x.Item, x.FixedIn))
		}
		all, err := a.store.PatchApprovals(r.Context())
		if err == nil {
			_, err = a.store.SetPatchDelivery(r.Context(), ofFixes(all, names), nil, false)
		}
		if err != nil {
			return 0, err
		}
		a.dropDeliveries(r.Context(), delivery.SystemTypes, "")
	}
	for _, x := range l.Apps {
		if _, err := a.store.SetThirdPartyDelivery(r.Context(), x.AppID, x.Version, nil, false); err != nil {
			return 0, err
		}
		base, _ := tpinstall.MacOnly(x.AppID)
		a.dropDeliveries(r.Context(), delivery.AppTypes, base)
	}
	what := clipList(strings.Join(l.Names, ", "), 1000)
	a.logger.Info("entrega automática parada, para ir por campanha", "atualizacoes", what, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, event, "", what+" · parada, para ir por campanha")
	return len(l.Names), nil
}

// announce: o que acontece depois de aprovar.
func (v *deliveryView) announce(machines int) string {
	if v.Off {
		return "A entrega automática está desligada: a correção vai quando alguém pedir."
	}
	return fmt.Sprintf("Vai sozinha %s: %s.", plural(machines, "ao computador que precisa", fmt.Sprintf("aos %d computadores que precisam", machines)), v.Text)
}

// deliveryStrip: a faixa da lista de Patch.
type deliveryStrip struct {
	Text   string
	Old    int // aprovados que não vão sozinhos
	CanAll bool
	Held   []heldRow
}

// heldRow: as que pararam pelo mesmo motivo.
type heldRow struct {
	Links        []heldLink
	N, More      int
	Text, Digest string
}

type heldLink struct{ Label, Href string }

func (a *api) deliveryStrip(ctx context.Context, items []patchItem, admin bool) (*deliveryStrip, error) {
	if !a.deliveryOn() {
		return nil, nil
	}
	v := &deliveryStrip{Text: a.deliveryText(), Old: len(notDelivered(items)), CanAll: admin}
	patches, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, err
	}
	apps, err := a.store.ThirdPartyApprovals(ctx)
	for _, g := range delivery.Together(delivery.Stops(patches, apps)) {
		h := heldRow{N: len(g), Text: texto.Capital(clipList(delivery.StopText(g[0].DeliveryStop), 300)), Digest: batchDigest(stopLabels(g))}
		for _, s := range g[:min(len(g), 6)] {
			h.Links = append(h.Links, heldLink{s.Label, alerts.DeliveryPath(s)})
		}
		h.More = len(g) - len(h.Links)
		v.Held = append(v.Held, h)
	}
	return v, err
}

type deliverAllView struct {
	pageBase
	Items, Machines int
	Text, Digest    string
	Rows            []batchRow
	More            int
}

// delivering marca o endereço de volta: o que acabou de ser aprovado vai sozinho, e a mensagem diz (andGoes).
func delivering(path string, deliver *time.Time) string {
	if deliver == nil {
		return path
	}
	return withParams(path, "vai", "1")
}

// andGoes completa a mensagem de quem acabou de aprovar.
func (a *api) andGoes(flash string, q url.Values) string {
	if flash == "" || !q.Has("vai") || !a.deliveryOn() {
		return flash
	}
	return flash + a.tgGoes(1)
}

// tgGoes: o mesmo, na resposta do robô, se algo foi aprovado.
func (a *api) tgGoes(approved int) string {
	if approved == 0 || !a.deliveryOn() {
		return ""
	}
	return " Vai sozinho a cada computador que precisa: " + a.deliveryText() + "."
}

// notDelivered: os aprovados, ainda pendentes no parque, cuja entrega está desligada (os de antes desta versão, ou os "só aprovar").
func notDelivered(items []patchItem) (out []patchItem) {
	for _, p := range items {
		if p.Approval != nil && p.Approval.DeliverSince == nil {
			out = append(out, p)
		}
	}
	return out
}

// deliverAllAction: as duas etapas do que mexe em muitos itens: conferir, e ligar só se a lista for a mesma que se conferiu.
func (a *api) deliverAllAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !a.deliveryOn() || a.compliance == nil {
		http.Redirect(w, r, "/painel/patch", http.StatusSeeOther)
		return
	}
	items, err := a.fleetItems(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "listar os itens pendentes", err)
		return
	}
	list := notDelivered(items)
	if len(list) == 0 {
		http.Redirect(w, r, "/painel/patch?status=aprovados", http.StatusSeeOther)
		return
	}
	digest := batchDigest(itemKeys(list))
	if r.PostFormValue("confirmar") == "1" && r.PostFormValue("resumo") == digest {
		keys := make([]store.PatchApproval, len(list))
		for i, p := range list {
			keys[i] = store.PatchApproval{Item: p.ID, FixedIn: p.FixedIn}
		}
		now := a.now()
		n, err := a.store.SetPatchDelivery(r.Context(), keys, &now, false)
		if err != nil {
			a.internalError(w, r, "ligar a entrega", err)
			return
		}
		a.delivery.Reset()
		a.logger.Info("entrega automática ligada para o que já estava aprovado", "itens", n, "username", s.Username, "request_id", RequestID(r.Context()))
		a.audit(r, s, "patch.entrega", "", fmt.Sprintf("%d item(ns) que já estavam aprovados · ligada", n))
		http.Redirect(w, r, "/painel/patch?status=aprovados&entregues="+strconv.Itoa(n), http.StatusSeeOther)
		return
	}
	v := deliverAllView{pageBase: a.baseFor(r.Context(), s, "Entregar o que já está aprovado", "patch"), Items: len(list), Digest: digest, Text: a.deliveryText()}
	if r.PostFormValue("confirmar") == "1" {
		v.Error = "A lista mudou desde a conferência. Confira de novo."
	}
	machines := map[string]bool{}
	for i, p := range list {
		for _, m := range p.Machines {
			machines[m.ID] = true
		}
		if i < fixSampleRows {
			v.Rows = append(v.Rows, batchRow{ID: p.ID, FixedIn: dash(p.FixedIn), Kind: dash(p.Kind), Severity: dash(p.Severity), Exploited: p.Exploited, Machines: len(p.Machines)})
		}
	}
	v.Machines, v.More = len(machines), len(list)-len(v.Rows)
	a.render(w, r, http.StatusOK, "patch-entrega", v)
}
