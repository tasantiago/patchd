package api

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tasantiago/patchd/internal/aftereffect"
	"github.com/tasantiago/patchd/internal/delivery"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Patch › Pendentes (Aula 13.1): a frota vista por item pendente, como o "Missing
// Patches" do ITOM. Cada linha é um item (pacote fonte do Linux, ou CVE do Windows e do
// macOS) com a correção que o resolve, e quantos sistemas ele afeta. Aprovar é por item E
// correção: a próxima correção do mesmo pacote volta a "aguardando".
//
// A aprovação só registra (quem, quando, por quê). A Aula 13.2 faz a aprovação mandar:
// atualização e campanha só com item aprovado.

const (
	patchPerPage  = 25
	maxApproveLen = 200 // item e correção: o mesmo limite do banco
	maxNoteLen    = 500
)

// patchMachine: uma máquina afetada por um item.
type patchMachine struct {
	ID, Name, OS, Catalog, Installed string
	Exploited                        bool
	// idx: a posição da máquina na lista do parque de onde a junção saiu. Os resumos que
	// contam máquinas por correção usam o número no lugar do ID como chave (waitingFixes).
	idx int
}

// patchItem: um item pendente na frota, com as máquinas que ele afeta.
type patchItem struct {
	ID, FixedIn, Kind, Severity, Note string
	Exploited                         bool
	Machines                          []patchMachine
	Catalogs                          []string
	Approval                          *store.PatchApproval
}

// severityRank ordena as severidades das fontes, que não usam os mesmos nomes (USN: high,
// MSRC: Critical/Important, Fedora: Moderate...).
func severityRank(s string) int {
	switch strings.ToLower(s) {
	case "critical", "crítica", "urgent":
		return 4
	case "high", "important", "alta":
		return 3
	case "medium", "moderate", "média":
		return 2
	case "low", "baixa", "negligible":
		return 1
	}
	return 0
}

func kindOf(unit string) string {
	switch unit {
	case "pacotes":
		return "Pacote"
	case "CVEs":
		return "CVE"
	}
	return ""
}

// aggregateItems junta as pendências da frota por item e correção. Ordem: com exploração
// conhecida primeiro, depois a severidade, depois quantos sistemas, depois o nome.
func aggregateItems(list []protocol.MachineItems, approvals []store.PatchApproval) []patchItem {
	approved := make(map[string]store.PatchApproval, len(approvals))
	for _, a := range approvals {
		approved[store.ApprovalKey(a.Item, a.FixedIn)] = a
	}
	byKey := map[string]*patchItem{}
	var order []string
	// Máquinas com a mesma avaliação (o mesmo produto e o mesmo build do Windows) trazem a
	// MESMA lista de itens, compartilhada: a chave de cada item e o que é do item (severidade,
	// exploração, catálogo) são resolvidos uma vez por lista, não uma vez por máquina. Num
	// parque de 4.000 máquinas eram mais de um milhão de chaves montadas a cada passada.
	type listKey struct {
		first         *protocol.PendingItem
		n             int
		unit, catalog string
	}
	resolved := map[listKey][]*patchItem{}
	keyOf := func(m *protocol.MachineItems) listKey {
		return listKey{&m.Items[0], len(m.Items), m.Unit, m.Catalog}
	}
	for i := range list {
		m := &list[i]
		if len(m.Items) == 0 {
			continue
		}
		lk := keyOf(m)
		if _, done := resolved[lk]; done {
			continue
		}
		ptrs := make([]*patchItem, len(m.Items))
		for j, it := range m.Items {
			k := store.ApprovalKey(it.ID, it.FixedIn)
			p := byKey[k]
			if p == nil {
				p = &patchItem{ID: it.ID, FixedIn: it.FixedIn, Kind: kindOf(m.Unit), Note: it.Note}
				if a, ok := approved[k]; ok {
					p.Approval = &a
				}
				byKey[k] = p
				order = append(order, k)
			}
			if severityRank(it.Severity) > severityRank(p.Severity) {
				p.Severity = it.Severity
			}
			p.Exploited = p.Exploited || it.Exploited
			if m.Catalog != "" && !slices.Contains(p.Catalogs, m.Catalog) {
				p.Catalogs = append(p.Catalogs, m.Catalog)
			}
			ptrs[j] = p
		}
		resolved[lk] = ptrs
	}
	// As máquinas entram em cada item já na ordem do nome: ordenar o parque uma vez custa
	// menos que ordenar a lista de máquinas de cada um dos milhares de itens.
	byName := make([]int, 0, len(list))
	lower := make([]string, len(list))
	for i := range list {
		if len(list[i].Items) > 0 {
			byName = append(byName, i)
			lower[i] = strings.ToLower(list[i].Hostname)
		}
	}
	slices.SortFunc(byName, func(a, b int) int {
		return cmp.Or(cmp.Compare(lower[a], lower[b]), cmp.Compare(list[a].MachineID, list[b].MachineID))
	})
	for _, i := range byName {
		m := &list[i]
		for j, p := range resolved[keyOf(m)] {
			it := &m.Items[j]
			p.Machines = append(p.Machines, patchMachine{ID: m.MachineID, Name: m.Hostname, OS: m.OS, Catalog: m.Catalog,
				Installed: it.Installed, Exploited: it.Exploited, idx: i})
		}
	}
	out := make([]patchItem, 0, len(order))
	for _, k := range order {
		p := byKey[k]
		slices.Sort(p.Catalogs)
		out = append(out, *p)
	}
	slices.SortStableFunc(out, func(a, b patchItem) int {
		return cmp.Or(
			cmp.Compare(btoi(b.Exploited), btoi(a.Exploited)),
			cmp.Compare(severityRank(b.Severity), severityRank(a.Severity)),
			cmp.Compare(len(b.Machines), len(a.Machines)),
			cmp.Compare(a.ID, b.ID),
			cmp.Compare(a.FixedIn, b.FixedIn))
	})
	return out
}

func patchItemPath(id, fixed string) string {
	return "/painel/patch/item?" + url.Values{"id": {id}, "fix": {fixed}}.Encode()
}

// --- Lista --------------------------------------------------------------------------

type patchRow struct {
	ID, FixedIn, Kind, Severity, Note, Catalogs, Href string
	Exploited                                         bool
	Machines                                          int
	ApprovedBy, ApprovedAt                            string
	Sel                                               string // valor do item no lote; vazio se já aprovado (Aula 13.4)
	Delivering                                        bool   // aprovado, e o servidor o leva sozinho (delivery.go)
}

type patchView struct {
	pageBase
	Unavailable                                string
	Total, Exploited, Waiting, Approved, Hosts int
	Status, Q                                  string
	KPIAll, KPIExpl, KPIWait, KPIApproved      string
	Rows                                       []patchRow
	Shown, Prev, Next                          string
	HasFilter                                  bool
	// Lote (Aula 13.4): admin marca na lista, ou leva todos os aguardando do filtro.
	CanBatch       bool
	FilterWaiting  int
	Page, MaxBatch int
	// Aula 15.9: o filtro é uma correção só (CVEs de um build): aprovar inteira.
	WholeFix  string
	WholeFixN int
	// Por correção (pedido de 04/11/2026): as linhas, e os filtros novos para o formulário.
	View     string
	FixRows  []fixRow
	OS, Sev  string
	Systems  []optView
	Sevs     []optView
	Pers     []optView
	ViewItem string // os links das duas visões, com o mesmo filtro
	ViewFix  string
	Per      int
	Deliver  *deliveryStrip // a entrega automática (delivery.go); nil: desligada
}

// patchQuery: o que a URL pede, conferido.
type patchQuery struct {
	Status, Q string
	Page      int
	// View: "" (por item) ou "correcao" (por correção: KB, versão do macOS, pacote).
	View string
	// OS: "windows", "linux" ou "macos"; Sev: "critica", "alta", "media" ou "baixa" (no mínimo).
	OS, Sev string
	Per     int
}

// patchPerPageOptions: os tamanhos de página oferecidos.
var patchPerPageOptions = []int{25, 50, 100, 200}

// sevFilters: o filtro de severidade e o nível mínimo de cada um (severityRank).
var sevFilters = map[string]int{"critica": 4, "alta": 3, "media": 2, "baixa": 1}

func parsePatchQuery(v url.Values) patchQuery {
	q := patchQuery{Page: 1, Q: strings.TrimSpace(v.Get("q")), Per: patchPerPage}
	q.Q = texto.Clip(q.Q, maxSearchLen) // Aula 20.3: sem partir caractere, sem UTF-8 inválido da URL
	if s := v.Get("status"); s == "aguardando" || s == "aprovados" || s == "exploradas" {
		q.Status = s
	}
	if n, _ := strconv.Atoi(v.Get("pagina")); n > 1 {
		q.Page = n
	}
	if v.Get("ver") == "correcao" {
		q.View = "correcao"
	}
	if o := v.Get("sistema"); o == "windows" || o == "linux" || o == "macos" {
		q.OS = o
	}
	if _, ok := sevFilters[v.Get("severidade")]; ok {
		q.Sev = v.Get("severidade")
	}
	if n, _ := strconv.Atoi(v.Get("por")); slices.Contains(patchPerPageOptions, n) {
		q.Per = n
	}
	return q
}

func (q patchQuery) href() string {
	v := url.Values{}
	if q.Status != "" {
		v.Set("status", q.Status)
	}
	if q.Q != "" {
		v.Set("q", q.Q)
	}
	if q.View != "" {
		v.Set("ver", q.View)
	}
	if q.OS != "" {
		v.Set("sistema", q.OS)
	}
	if q.Sev != "" {
		v.Set("severidade", q.Sev)
	}
	if q.Per != patchPerPage && q.Per > 0 {
		v.Set("por", strconv.Itoa(q.Per))
	}
	if q.Page > 1 {
		v.Set("pagina", strconv.Itoa(q.Page))
	}
	if len(v) == 0 {
		return "/painel/patch"
	}
	return "/painel/patch?" + v.Encode()
}

func filterPatch(items []patchItem, q patchQuery) []patchItem {
	needle := foldText(q.Q)
	out := []patchItem{}
	for _, p := range items {
		switch q.Status {
		case "aguardando":
			if p.Approval != nil {
				continue
			}
		case "aprovados":
			if p.Approval == nil {
				continue
			}
		case "exploradas":
			if !p.Exploited {
				continue
			}
		}
		if q.OS != "" && itemOS(p) != q.OS {
			continue
		}
		if q.Sev != "" && severityRank(p.Severity) < sevFilters[q.Sev] {
			continue
		}
		if needle != "" && !strings.Contains(foldText(p.ID+" "+p.FixedIn+" "+p.Note), needle) {
			continue
		}
		out = append(out, p)
	}
	return out
}

func (a *api) patchPage(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Query().Get("aba") {
	case "fontes":
		a.patchSourcesPage(w, r)
		return
	case "terceiros":
		a.thirdPartyTab(w, r)
		return
	case "geral":
		a.patchOverview(w, r)
		return
	}
	q := parsePatchQuery(r.URL.Query())
	v := patchView{pageBase: a.base(r, "Patch", "patch"), Status: q.Status, Q: q.Q, HasFilter: q.Status != "" || q.Q != "" || q.OS != "" || q.Sev != "",
		MaxBatch: maxApproveBatch, View: q.View, OS: q.OS, Sev: q.Sev, Per: q.Per}
	for _, o := range []struct{ V, L string }{{"", "Todos os sistemas"}, {"windows", "Windows"}, {"linux", "Linux"}, {"macos", "macOS"}} {
		v.Systems = append(v.Systems, optView{Value: o.V, Label: o.L, Selected: o.V == q.OS})
	}
	for _, o := range []struct{ V, L string }{{"", "Qualquer severidade"}, {"critica", "Crítica"}, {"alta", "Alta ou mais"}, {"media", "Média ou mais"}, {"baixa", "Baixa ou mais"}} {
		v.Sevs = append(v.Sevs, optView{Value: o.V, Label: o.L, Selected: o.V == q.Sev})
	}
	for _, n := range patchPerPageOptions {
		v.Pers = append(v.Pers, optView{Value: strconv.Itoa(n), Label: strconv.Itoa(n), Selected: n == q.Per})
	}
	vi, vf := q, q
	vi.View, vf.View, vi.Page, vf.Page = "", "correcao", 1, 1
	v.ViewItem, v.ViewFix = vi.href(), vf.href()
	v.Flash, v.Error = batchFlash(r.URL.Query())
	if a.compliance == nil {
		v.Unavailable = "Os itens pendentes exigem o PostgreSQL com o catálogo."
		a.render(w, r, http.StatusOK, "patch", v)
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
	hosts := map[string]bool{}
	for _, p := range items {
		v.Total++
		if p.Exploited {
			v.Exploited++
		}
		if p.Approval != nil {
			v.Approved++
		} else {
			v.Waiting++
		}
		for _, m := range p.Machines {
			hosts[m.ID] = true
		}
	}
	v.Hosts = len(hosts)
	if v.Deliver, err = a.deliveryStrip(r.Context(), items, v.Admin); err != nil {
		a.internalError(w, r, "ler a entrega automática", err)
		return
	}
	v.Flash = a.andGoes(v.Flash, r.URL.Query())
	if n, _ := strconv.Atoi(r.URL.Query().Get("entregues")); n > 0 && v.Deliver != nil {
		v.Flash = fmt.Sprintf("%d %s: %s.", n, plural(n, "correção passa a ir sozinha", "correções passam a ir sozinhas"), v.Deliver.Text)
	}
	if n, _ := strconv.Atoi(r.URL.Query().Get("retomadas")); n > 0 && v.Deliver != nil {
		v.Flash = fmt.Sprintf("%d entregas retomadas: os computadores em que não deu certo tentam de novo, %s.", n, v.Deliver.Text)
	}
	kpi := func(status string) string {
		k := q
		k.Status, k.Page = status, 1
		return k.href()
	}
	v.KPIAll, v.KPIExpl, v.KPIWait, v.KPIApproved = kpi(""), kpi("exploradas"), kpi("aguardando"), kpi("aprovados")

	found := filterPatch(items, q)
	if q.View == "correcao" {
		a.patchFixView(w, r, &v, q, found)
		return
	}
	for _, p := range found {
		if p.Approval == nil {
			v.FilterWaiting++
		}
	}
	v.CanBatch = v.Admin && v.FilterWaiting > 0
	if v.Admin && q.Q != "" {
		v.WholeFix, v.WholeFixN = singleFix(found)
	}
	pages := max(1, (len(found)+q.Per-1)/q.Per)
	q.Page = min(q.Page, pages)
	v.Page = q.Page
	from, to := (q.Page-1)*q.Per, min(q.Page*q.Per, len(found))
	if len(found) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(found))
	}
	if q.Page > 1 {
		p := q
		p.Page--
		v.Prev = p.href()
	}
	if q.Page < pages {
		p := q
		p.Page++
		v.Next = p.href()
	}
	for _, p := range found[from:to] {
		row := patchRow{ID: p.ID, FixedIn: dash(p.FixedIn), Kind: dash(p.Kind), Severity: dash(p.Severity), Note: p.Note,
			Catalogs: dash(strings.Join(p.Catalogs, ", ")), Exploited: p.Exploited, Machines: len(p.Machines),
			Href: patchItemPath(p.ID, p.FixedIn)}
		if p.Approval != nil {
			row.ApprovedBy, row.ApprovedAt, row.Delivering = p.Approval.ApprovedBy, a.stamp(p.Approval.ApprovedAt), v.Deliver != nil && p.Approval.DeliverSince != nil
		} else {
			row.Sel = batchSel(p.ID, p.FixedIn)
		}
		v.Rows = append(v.Rows, row)
	}
	a.render(w, r, http.StatusOK, "patch", v)
}

// --- Item ---------------------------------------------------------------------------

type patchItemView struct {
	pageBase
	Item                  patchItem
	Pending               bool // ainda pendente em alguma máquina
	ApprovedAt            string
	CanApprove, CanRevoke bool
	MaxNote               int
	Deliver               *deliverChoice // a pergunta ao aprovar
	Delivery              *deliveryView  // o andamento, depois de aprovado
	Effect                string         // o que começou depois dela (aftereffect.go)
}

func (a *api) patchItemPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	id, fixed := q.Get("id"), q.Get("fix")
	v := patchItemView{pageBase: a.base(r, "Item pendente", "patch"), MaxNote: maxNoteLen}
	switch {
	case q.Has("aprovado"):
		v.Flash = "Item aprovado: o registro guarda quem aprovou e quando."
	case q.Has("entrega"):
		v.Flash = deliveryFlash(q.Get("entrega"), a.deliveryText())
	case q.Has("revogado"):
		v.Flash = "Aprovação revogada: o item volta a aguardar aprovação."
	case q.Get("erro") == "ja-aprovado":
		v.Error = "Este item, com esta correção, já estava aprovado; a aprovação original foi mantida."
	case q.Get("erro") == "nao-pendente":
		v.Error = "O item não está pendente em nenhuma máquina na avaliação de agora; nada foi aprovado."
	case q.Get("erro") == "nota":
		v.Error = fmt.Sprintf("A observação tem no máximo %d caracteres.", maxNoteLen)
	}
	if id == "" || a.compliance == nil {
		a.render(w, r, http.StatusNotFound, "patch-nao-encontrado", v.pageBase)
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
	k := store.ApprovalKey(id, fixed)
	for _, p := range items {
		if store.ApprovalKey(p.ID, p.FixedIn) == k {
			v.Item, v.Pending = p, true
		}
	}
	if !v.Pending {
		// Não está mais pendente: mostra a aprovação, se houver, para poder revogar.
		approvals, err := a.store.PatchApprovals(r.Context())
		if err != nil {
			a.internalError(w, r, "listar aprovações", err)
			return
		}
		for _, ap := range approvals {
			if store.ApprovalKey(ap.Item, ap.FixedIn) == k {
				v.Item = patchItem{ID: ap.Item, FixedIn: ap.FixedIn, Approval: &ap}
			}
		}
		if v.Item.ID == "" {
			a.render(w, r, http.StatusNotFound, "patch-nao-encontrado", v.pageBase)
			return
		}
	}
	v.Title = v.Item.ID
	v.Effect = a.effectOn(r.Context(), func(s aftereffect.Suspect) bool {
		return s.Type != jobs.TypeThirdParty && s.Covers(v.Item.ID, v.Item.FixedIn)
	})
	if v.Item.Approval != nil {
		v.ApprovedAt = a.stamp(v.Item.Approval.ApprovedAt)
	}
	v.CanApprove = v.Admin && v.Pending && v.Item.Approval == nil
	v.CanRevoke, v.Deliver = v.Admin && v.Item.Approval != nil, a.deliverChoice()
	if v.Delivery, err = a.deliveryOf(r.Context(), v.Item, v.Admin); err != nil {
		a.internalError(w, r, "ler a entrega da correção", err)
		return
	}
	switch going := v.Delivery != nil && v.Delivery.On; {
	case going && q.Has("aprovado"):
		v.Flash = "Item aprovado. " + v.Delivery.announce(len(v.Item.Machines))
	case going && q.Has("revogado") && v.Item.Approval == nil && !v.Delivery.Off:
		v.Flash += " A correção continua indo, por outra CVE aprovada dela: para segurar, use Parar a entrega, abaixo."
	}
	a.render(w, r, http.StatusOK, "patch-item", v)
}

// --- Ações --------------------------------------------------------------------------

// patchForm lê e confere o item e a correção do formulário.
func patchForm(r *http.Request) (id, fixed string, ok bool) {
	id, fixed = strings.TrimSpace(r.PostFormValue("id")), strings.TrimSpace(r.PostFormValue("fix"))
	return id, fixed, id != "" && len(id) <= maxApproveLen && len(fixed) <= maxApproveLen
}

// approvePatchAction aprova um item com a sua correção. Só o que está pendente agora em
// alguma máquina: aprovar um nome qualquer não deixa rastro útil.
func (a *api) approvePatchAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, fixed, ok := patchForm(r)
	if !ok || a.compliance == nil {
		http.Redirect(w, r, "/painel/patch", http.StatusSeeOther)
		return
	}
	back := patchItemPath(id, fixed)
	note := strings.TrimSpace(r.PostFormValue("nota"))
	if utf8.RuneCountInString(note) > maxNoteLen {
		http.Redirect(w, r, back+"&erro=nota", http.StatusSeeOther)
		return
	}
	deliver := a.deliverNow(r)
	problem, err := a.approvePatchItem(r.Context(), id, fixed, s.Username, note, deliver)
	if err != nil {
		a.internalError(w, r, "aprovar o item", err)
		return
	}
	if problem != "" {
		http.Redirect(w, r, back+"&erro="+problem, http.StatusSeeOther)
		return
	}
	a.logger.Info("patch aprovado", "item", id, "fixed_in", fixed, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "patch.aprovar", id, "correção "+fixed+deliverMark(deliver))
	http.Redirect(w, r, back+"&aprovado=1", http.StatusSeeOther)
}

// approvePatchItem: a aprovação do painel e do robô do Telegram. problem: "nao-pendente" (o
// item não está pendente em nenhuma máquina) ou "ja-aprovado". deliver: desde quando ela é entregue sozinha (nil: só quando alguém pede).
func (a *api) approvePatchItem(ctx context.Context, id, fixed, by, note string, deliver *time.Time) (problem string, err error) {
	items, err := a.fleetItems(ctx)
	if err != nil {
		return "", err
	}
	if !slices.ContainsFunc(items, func(p patchItem) bool { return p.ID == id && p.FixedIn == fixed }) {
		return "nao-pendente", nil
	}
	created, err := a.store.ApprovePatch(ctx, store.PatchApproval{Item: id, FixedIn: fixed, ApprovedBy: by, Note: note, DeliverSince: deliver})
	if err != nil || created {
		a.delivery.Reset()
		return "", err
	}
	return "ja-aprovado", nil
}

// revokePatchAction revoga a aprovação; o log guarda quem revogou.
func (a *api) revokePatchAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, fixed, ok := patchForm(r)
	if !ok {
		http.Redirect(w, r, "/painel/patch", http.StatusSeeOther)
		return
	}
	removed, err := a.store.RevokePatch(r.Context(), id, fixed)
	if err != nil {
		a.internalError(w, r, "revogar a aprovação", err)
		return
	}
	if removed {
		a.logger.Info("aprovação de patch revogada", "item", id, "fixed_in", fixed, "username", s.Username, "request_id", RequestID(r.Context()))
		a.audit(r, s, "patch.revogar", id, "correção "+fixed)
		a.dropDeliveries(r.Context(), delivery.SystemTypes, "")
	}
	http.Redirect(w, r, patchItemPath(id, fixed)+"&revogado=1", http.StatusSeeOther)
}

// --- Aprovação nas pendências da máquina (Aula 13.2) --------------------------------

// pendingRow: uma pendência no detalhe da máquina, com a aprovação.
type pendingRow struct {
	protocol.PendingItem
	Approved bool
	Href     string // o item em Patch, onde se aprova
	CanPick  bool   // pode ir num job update: Linux (tem pacotes) e aprovado
}

func pendingRows(items []protocol.PendingItem, approvals []store.PatchApproval) []pendingRow {
	ok := make(map[string]bool, len(approvals))
	for _, a := range approvals {
		ok[store.ApprovalKey(a.Item, a.FixedIn)] = true
	}
	out := make([]pendingRow, 0, len(items))
	for _, it := range items {
		approved := ok[store.ApprovalKey(it.ID, it.FixedIn)]
		out = append(out, pendingRow{PendingItem: it, Approved: approved, Href: patchItemPath(it.ID, it.FixedIn),
			CanPick: approved && len(it.Packages) > 0})
	}
	return out
}
