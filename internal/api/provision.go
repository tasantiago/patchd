package api

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/patrimonio"
	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/ui"
	"github.com/tasantiago/patchd/internal/winmedia"
)

// Provisionamento de computadores (docs/provisionamento.md): quem atende acha o computador pelo tombo ou pela série, diz qual imagem ele leva e para
// onde ele vai; a ficha acompanha até a entrega. O patchd não formata nada à distância: quem formata é o técnico, com o instalador do sistema.

const (
	provisionHref = "/painel/provisionamento"
	imagesHref    = "/painel/imagens"
	// maxProvisionHits: quantos computadores a busca oferece antes de pedir mais letras.
	maxProvisionHits = 20
	// maxProvisionClosed: as fichas encerradas que a página mostra.
	maxProvisionClosed = 6
	// maxProvisionUnits: os setores do patrimônio que o formulário sugere.
	maxProvisionUnits = 1500
)

func provisionPath(id int64) string { return fmt.Sprintf("%s/%d", provisionHref, id) }

// stageQuiet: a instalação que não dá sinal há mais tempo que isso parou, ou espera alguém responder uma pergunta.
const stageQuiet = 3 * time.Hour

func (a *api) provisionQuiet(o provision.Order) bool {
	return o.State == provision.Installing && o.StageAt != nil && a.now().Sub(*o.StageAt) > stageQuiet
}

// stageView: o último sinal que o pen drive deu.
type stageView struct {
	Text, When         string
	Bad, Quiet, Copied bool
	Again              bool // ele está parado, à espera de alguém liberar
	Failed             bool // o instalador parou com erro; o disco pode estar pela metade
	Why                string
}

// provisionClass: a cor do estado.
func provisionClass(state string) string {
	switch state {
	case provision.Prepared:
		return "atencao"
	case provision.Authorized, provision.Installing, provision.Installed, provision.Delivered:
		return "ok"
	}
	return ""
}

type provisionRow struct {
	provision.Order
	Href, StateText, Class string
	Place                  string // setor, sala e prédio, numa linha
	Created, Closed        string
	Expires                string // até quando vale a autorização
}

// provisionPlace: para onde vai, do mais perto da pessoa ao mais longe.
func provisionPlace(o provision.Order) string {
	var out []string
	for _, s := range []string{o.Unit, texto.PlaceName(o.Room), texto.PlaceName(o.Building)} {
		if s != "" {
			out = append(out, s)
		}
	}
	return strings.Join(out, " · ")
}

func (a *api) provisionRow(o provision.Order) provisionRow {
	r := provisionRow{Order: o, Href: provisionPath(o.ID), StateText: provision.StateLabel(o.State), Class: provisionClass(o.State), Place: provisionPlace(o), Created: a.stamp(o.CreatedAt)}
	if o.ClosedAt != nil {
		r.Closed = a.stamp(*o.ClosedAt)
	}
	if o.ExpiresAt != nil {
		r.Expires = a.stamp(*o.ExpiresAt)
	}
	if o.Expired(a.now()) {
		r.StateText, r.Class = "a autorização venceu", "atencao"
	}
	return r
}

type provisionListView struct {
	pageBase
	Open       []orderCard // o que pede atenção primeiro, e depois pelo caminho
	Closed     []provisionRow
	Images     int // em uso
	Q          string
	Stages     []stageTile
	Stage      string // o filtro: a etapa escolhida (stageTile.ID)
	Total      int    // em andamento, sem o filtro
	StillInUse []stillInUse
}

// provisionListPage: GET /painel/provisionamento (etapa: só os computadores que estão nela).
func (a *api) provisionListPage(w http.ResponseWriter, r *http.Request) {
	v := provisionListView{pageBase: a.base(r, "Provisionamento", "provisionamento")}
	if n, _ := strconv.Atoi(r.URL.Query().Get("feitas")); n > 0 && n <= provision.MaxBatch {
		v.Flash = countOf(n, "Uma ficha aberta.", "%d fichas abertas.") + " Falta autorizar a formatação."
	}
	l, err := a.store.ProvisionOrders(r.Context(), store.ProvisionFilter{Limit: 2000})
	if err != nil {
		a.internalError(w, r, "ler as fichas", err)
		return
	}
	book, err := a.store.ProvisionPlaybook(r.Context())
	if err != nil {
		a.internalError(w, r, "ler o roteiro", err)
		return
	}
	var open []orderCard
	for _, o := range l {
		if o.ClosedAt == nil {
			open = append(open, a.orderCard(o, book, v.Support, a.mayAuthorizeFormat(v.Session.Role)))
		} else if len(v.Closed) < maxProvisionClosed {
			v.Closed = append(v.Closed, a.provisionRow(o))
		}
	}
	sortCards(open)
	v.Total, v.Stages = len(open), stageTiles(open, r.URL.Query().Get("etapa"), v.Support, a.mayAuthorizeFormat(v.Session.Role) && v.Admin)
	for _, s := range v.Stages {
		if s.On {
			v.Stage = s.ID
		}
	}
	for _, c := range open {
		if v.Stage == "" || stageIDs[c.Lane] == v.Stage {
			v.Open = append(v.Open, c)
		}
	}
	if slices.ContainsFunc(l, func(o provision.Order) bool { return o.ReplacesID != "" && o.State == provision.Delivered }) {
		all, err := a.equipByID(r.Context())
		if err != nil {
			a.internalError(w, r, "ler os computadores", err)
			return
		}
		v.StillInUse = a.replacedStillInUse(all, l)
	}
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	for _, i := range images {
		if i.Active {
			v.Images++
		}
	}
	a.render(w, r, http.StatusOK, "provisionamento", v)
}

// provisionTarget é o computador que a busca achou, no parque ou só no patrimônio.
type provisionTarget struct {
	equip
	Href, Local, Who string
}

// Linux: para o desenho do sistema, na lista.
func (t provisionTarget) Linux() bool {
	return t.OS != "" && !strings.Contains(strings.ToLower(t.OS), "windows")
}

// nameTombos: os números do nome do computador que podem ser o tombo dele, quando o patrimônio não diz qual é (ou ninguém o importou). Os curtos ficam de
// fora: costumam ser a sala ou o andar.
func nameTombos(e equip) []string {
	if e.Asset.Tombo != "" {
		return nil
	}
	return slices.DeleteFunc(patrimonio.Tombos(e.Name), func(t string) bool { return len(t) < 4 })
}

// provisionFind acha o computador pelo tombo, pela série ou pelo nome. hits com um só: é ele. asset: o bem do patrimônio, sem computador no parque.
func provisionFind(all []equip, assets map[string]store.AssetLocation, q string) (hits []equip, asset store.AssetLocation) {
	q = provision.Line(q)
	if q == "" {
		return nil, asset
	}
	tombo := patrimonio.Normalize(q)
	serial, _ := identity.NormalizeSerial(q)
	pick := func(is func(e equip) bool) []equip {
		var out []equip
		for _, e := range all {
			if is(e) {
				out = append(out, e)
			}
		}
		return out
	}
	if hits = pick(func(e equip) bool { return strings.EqualFold(e.Name, q) || tombo != "" && e.Asset.Tombo == tombo }); len(hits) > 0 {
		return hits, asset
	}
	if hits = pick(func(e equip) bool { s, ok := identity.NormalizeSerial(e.Serial); return ok && s == serial }); len(hits) > 0 {
		return hits, asset
	}
	if as, ok := assets[tombo]; ok && tombo != "" {
		return nil, as
	}
	if hits = pick(func(e equip) bool { return tombo != "" && slices.Contains(nameTombos(e), tombo) }); len(hits) > 0 {
		return hits, asset
	}
	if len(q) < 3 {
		return nil, asset
	}
	low := strings.ToLower(q)
	return pick(func(e equip) bool { return strings.Contains(strings.ToLower(e.Name), low) }), asset
}

// provisionForm é a ficha no formulário, nova ou de volta com um erro.
type provisionForm struct {
	provision.Order
	Action string
	New    bool
	Images []provision.Image
	Why    string // por que esta imagem veio escolhida
	Units  []string
	Places []string
	Known  string // o computador do parque, em uma linha
	Groups []groupChoice
	Old    string // o nome do computador que este substitui
}

// ManyImages: com muitas, a lista de escolher; com poucas, um cartão para cada uma.
func (f provisionForm) ManyImages() bool { return len(f.Images) > 12 }

// HasExtras: a parte opcional já tem algo escrito, e por isso nasce aberta.
func (f provisionForm) HasExtras() bool { return f.Old != "" || f.Ticket != "" || f.Reason != "" }

// groupChoice é um grupo da Padronização, marcado quando o computador (ou o último do setor) já estava nele.
type groupChoice struct {
	ID          int64
	Name, About string
	On          bool
}

type provisionNewView struct {
	pageBase
	Q       string
	Hits    []provisionTarget
	More    bool
	Form    *provisionForm
	Note    string
	Unknown bool
	NoImage bool   // não há imagem em uso para escolher
	Swap    string // a troca: o computador antigo, em uma linha
	SwapID  string
}

// provisionNewPage: GET /painel/provisionamento/nova (q: tombo, série ou nome; maquina: a escolhida).
func (a *api) provisionNewPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	ctx, q := r.Context(), provision.Line(r.URL.Query().Get("q"))
	q = texto.Clip(q, 120)
	v := provisionNewView{pageBase: a.baseFor(ctx, s, "Preparar um computador", "provisionamento"), Q: q}
	fail := func(what string, err error) { a.internalError(w, r, what, err) }
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		fail("ler as imagens", err)
		return
	}
	if v.NoImage = !slices.ContainsFunc(images, func(i provision.Image) bool { return i.Active }); v.NoImage {
		a.render(w, r, http.StatusOK, "provisionamento-nova", v) // sem o que instalar, a ficha não abre: antes de tudo, a imagem
		return
	}
	all, err := a.fleetEquip(ctx)
	if err != nil {
		fail("ler os computadores", err)
		return
	}
	assets, err := a.assetMap(ctx)
	if err != nil {
		fail("ler o patrimônio", err)
		return
	}
	// A troca: o antigo já está escolhido, e falta dizer qual é o novo.
	var old *equip
	if id := r.URL.Query().Get("substitui"); id != "" {
		i := slices.IndexFunc(all, func(e equip) bool { return e.ID == id })
		if i < 0 {
			http.NotFound(w, r)
			return
		}
		if by, err := a.replacedBy(ctx, id); err != nil {
			fail("ler as fichas", err)
			return
		} else if by != nil && by.ClosedAt == nil {
			http.Redirect(w, r, provisionPath(by.ID)+"?feito=troca", http.StatusSeeOther)
			return
		}
		old = &all[i]
		v.Title, v.SwapID, v.Swap = "Trocar o "+cmp.Or(firstLabel(old.Name), short(old.ID)), id, strings.Join(append([]string{previousText(*old)}, whoUses(*old)...), " · ")
	}
	link := func(id string) string {
		q := url.Values{"maquina": {id}}
		if old != nil {
			q.Set("substitui", old.ID)
		}
		return provisionHref + "/nova?" + q.Encode()
	}
	var hits []equip
	var asset store.AssetLocation
	if id := r.URL.Query().Get("maquina"); id != "" {
		for _, e := range all {
			if e.ID == id {
				hits = []equip{e}
			}
		}
		if len(hits) == 0 {
			http.NotFound(w, r)
			return
		}
	} else {
		if q == "" {
			a.render(w, r, http.StatusOK, "provisionamento-nova", v)
			return
		}
		hits, asset = provisionFind(all, assets, q)
	}
	var o provision.Order
	switch {
	case len(hits) > 1:
		v.More = len(hits) > maxProvisionHits
		slices.SortStableFunc(hits, func(x, y equip) int { return cmp.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name)) })
		for _, e := range hits[:min(len(hits), maxProvisionHits)] {
			v.Hits = append(v.Hits, provisionTarget{equip: e, Href: link(e.ID), Local: e.localText(), Who: strings.Join(whoUses(e), ", ")})
		}
		a.render(w, r, http.StatusOK, "provisionamento-nova", v)
		return
	case len(hits) == 1:
		if o = orderFrom(hits[0]); o.Tombo == "" { // sem o patrimônio importado: o tombo é o que a pessoa escreveu, se for ele que está no nome
			if t := patrimonio.Normalize(q); t != "" && slices.Contains(nameTombos(hits[0]), t) {
				o.Tombo = t
			}
		}
	case asset.Tombo != "":
		o = provision.Order{Tombo: asset.Tombo, Building: asset.Building, Room: asset.Room, Unit: asset.Unit}
		v.Note = "Está no patrimônio" + map[bool]string{true: " (" + asset.Description + ")"}[asset.Description != ""] + ", e ainda não tem o agente: confira o número de série na etiqueta do equipamento."
	default:
		v.Unknown = true
		if o.Tombo = patrimonio.Normalize(q); o.Tombo == "" {
			if s, ok := identity.NormalizeSerial(q); ok {
				o.Serial = s
			}
		}
	}
	// Já tem ficha aberta: é ela que interessa.
	if old != nil {
		if old.ID == o.MachineID {
			v.Error = "Este é o próprio computador antigo: diga qual é o que vai no lugar dele."
			a.render(w, r, http.StatusOK, "provisionamento-nova", v)
			return
		}
		// O novo vai para onde o antigo está, e não para onde o patrimônio o guardava.
		o.Unit, o.Building, o.Room, o.Person = "", "", "", ""
		takePlace(&o, *old)
	}
	if open, err := a.openProvision(ctx, o); err != nil {
		fail("ler as fichas", err)
		return
	} else if open != nil {
		http.Redirect(w, r, provisionPath(open.ID)+"?feito=ja", http.StatusSeeOther)
		return
	}
	if o.Hostname == "" {
		o.Hostname = suggestHostname(o.Tombo, all, assets)
	}
	if v.Form, err = a.provisionForm(ctx, o, all, assets); err != nil {
		fail("montar a ficha", err)
		return
	}
	v.Form.Action, v.Form.New = provisionHref, true
	a.render(w, r, http.StatusOK, "provisionamento-nova", v)
}

// orderFrom: a ficha com o que já se sabe do computador do parque.
func orderFrom(e equip) provision.Order {
	o := provision.Order{MachineID: e.ID, Tombo: e.Asset.Tombo, Building: e.Asset.Building, Room: e.Asset.Room, Unit: e.Asset.Unit}
	if s, ok := identity.NormalizeSerial(e.Serial); ok {
		o.Serial = s
	}
	name, _, _ := strings.Cut(e.Name, ".")
	if provision.CheckHostname(name, provision.Windows) == nil {
		o.Hostname = strings.ToUpper(name)
	}
	if who := whoUses(e); len(who) == 1 {
		o.Person = texto.Clip(who[0], provision.MaxPerson)
	}
	return o
}

func suggestHostname(tombo string, all []equip, assets map[string]store.AssetLocation) string {
	names := make([]string, 0, len(all))
	for _, e := range all {
		names = append(names, e.Name)
	}
	return provision.SuggestName(tombo, names, func(t string) bool { _, ok := assets[t]; return ok })
}

// openProvision: a ficha aberta do computador (nil: nenhuma).
func (a *api) openProvision(ctx context.Context, o provision.Order) (*provision.Order, error) {
	for _, f := range []store.ProvisionFilter{{MachineID: o.MachineID}, {Tombo: o.Tombo}, {Serial: o.Serial}} {
		if f == (store.ProvisionFilter{}) {
			continue
		}
		f.Open, f.Limit = true, 1
		l, err := a.store.ProvisionOrders(ctx, f)
		if err != nil {
			return nil, err
		}
		if len(l) > 0 {
			return &l[0], nil
		}
	}
	return nil, nil
}

// provisionForm junta à ficha as imagens em uso, com a que mais serve já escolhida, e os setores e prédios do patrimônio para completar.
func (a *api) provisionForm(ctx context.Context, o provision.Order, all []equip, assets map[string]store.AssetLocation) (*provisionForm, error) {
	f := &provisionForm{Order: o, Old: o.Replaces}
	for _, e := range all {
		if o.ReplacesID != "" && e.ID == o.ReplacesID {
			f.Old = cmp.Or(firstLabel(e.Name), e.ID)
		}
	}
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		return nil, err
	}
	for _, i := range images {
		if i.Active || i.ID == o.ImageID {
			f.Images = append(f.Images, i)
		}
	}
	osNow := ""
	for _, e := range all {
		if o.MachineID != "" && e.ID == o.MachineID {
			f.Known = strings.Join(slices.DeleteFunc([]string{e.Name, e.OS, texto.Model(e.Manufacturer, e.Model), e.localText()}, func(s string) bool { return s == "" }), " · ")
			osNow = strings.ToLower(e.OS)
		}
	}
	if o.ImageID == 0 {
		past, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 2000})
		if err != nil {
			return nil, err
		}
		f.ImageID, f.Why = suggestImage(f.Images, past, o.Unit, osNow)
	}
	f.Units, f.Places = assetNames(assets)
	groups, err := a.standardGroups(ctx)
	if err != nil {
		return nil, err
	}
	if o.ID == 0 && o.Standards == nil && len(groups) > 0 { // a ficha nova começa com o que o computador, ou o último do setor, já tem
		past, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Limit: 2000})
		if err != nil {
			return nil, err
		}
		o.Standards = suggestGroups(groups, past, o)
	}
	for _, g := range groups {
		f.Groups = append(f.Groups, groupChoice{g.ID, g.Name, g.Description, slices.Contains(o.Standards, g.ID)})
	}
	return f, nil
}

// standardGroups: os grupos da Padronização em que um computador entra: ativos, e que não valem para todos.
func (a *api) standardGroups(ctx context.Context) ([]store.StandardizationPolicy, error) {
	all, err := a.store.StandardizationPolicies(ctx)
	return slices.DeleteFunc(all, func(p store.StandardizationPolicy) bool { return !p.Enabled || p.AllMachines }), err
}

// suggestGroups: os grupos em que o registro de antes está; sem nenhum, os da última ficha do mesmo setor. past vem da mais nova para a mais antiga.
func suggestGroups(groups []store.StandardizationPolicy, past []provision.Order, o provision.Order) []int64 {
	var out []int64
	for _, g := range groups {
		if m := before(o); m != "" && slices.Contains(g.Machines, m) {
			out = append(out, g.ID)
		}
	}
	if len(out) > 0 || o.Unit == "" {
		return out
	}
	var last *provision.Order
	for i, x := range past {
		if strings.EqualFold(x.Unit, o.Unit) && x.State != provision.Canceled && len(x.Standards) > 0 && (last == nil || x.ID > last.ID) {
			last = &past[i]
		}
	}
	if last == nil {
		return nil
	}
	for _, g := range groups {
		if slices.Contains(last.Standards, g.ID) {
			out = append(out, g.ID)
		}
	}
	return out
}

// groupNames: os nomes dos grupos, na ordem deles. O que foi excluído não aparece.
func groupNames(groups []store.StandardizationPolicy, ids []int64) string {
	var out []string
	for _, g := range groups {
		if slices.Contains(ids, g.ID) {
			out = append(out, g.Name)
		}
	}
	return strings.Join(out, ", ")
}

// assetNames: os setores e os prédios do patrimônio, para completar o que se escreve.
func assetNames(assets map[string]store.AssetLocation) (units, places []string) {
	u, p := map[string]bool{}, map[string]bool{}
	for _, as := range assets {
		u[as.Unit], p[as.Building] = true, true
	}
	return sortedKeys(u, maxProvisionUnits), sortedKeys(p, maxProvisionUnits)
}

func sortedKeys(m map[string]bool, most int) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		if k != "" {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out[:min(len(out), most)]
}

// suggestImage: a que o mesmo setor recebeu por último; senão, a mais usada do sistema que o computador tem hoje. past vem da mais nova para a mais antiga.
func suggestImage(images []provision.Image, past []provision.Order, unit, osNow string) (int64, string) {
	active := map[int64]bool{}
	for _, i := range images {
		active[i.ID] = i.Active
	}
	if unit != "" {
		var last *provision.Order
		for i, o := range past {
			if strings.EqualFold(o.Unit, unit) && o.State != provision.Canceled && active[o.ImageID] && (last == nil || o.ID > last.ID) {
				last = &past[i]
			}
		}
		if last != nil {
			return last.ImageID, "a última que este setor recebeu"
		}
	}
	want := provision.Windows
	if osNow != "" && !strings.Contains(osNow, "windows") {
		want = provision.Linux
	}
	best := provision.Image{}
	for _, i := range images {
		if i.Active && i.OS == want && (best.ID == 0 || i.Uses > best.Uses) {
			best = i
		}
	}
	if best.ID == 0 || best.Uses == 0 && len(images) > 1 {
		return 0, "" // sem costume nenhum, quem escolhe é a pessoa
	}
	return best.ID, "a mais usada neste sistema"
}

// readProvision lê e confere o formulário da ficha. saved: a ficha como está gravada, ao alterar. problem: a frase para a tela.
func (a *api) readProvision(r *http.Request, saved provision.Order) (o provision.Order, image provision.Image, problem string, err error) {
	f := r.PostFormValue
	o = provision.Order{Tombo: f("tombo"), Serial: f("serie"), MachineID: f("maquina"), Hostname: f("nome"), Building: f("predio"), Room: f("sala"), Unit: f("setor"),
		Person: f("pessoa"), Ticket: f("chamado"), Reason: f("motivo")}
	o.ImageID, _ = strconv.ParseInt(f("imagem"), 10, 64)
	o.Replaces = texto.Clip(provision.Line(f("substitui")), 400) // o que a pessoa escreveu volta ao formulário, se faltar alguma coisa
	o.Normalize()
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		return o, image, "", err
	}
	for _, i := range images {
		if i.ID == o.ImageID {
			image = i
		}
	}
	if image.ID == 0 {
		return o, image, "escolha a imagem", nil
	}
	o.ImageName = image.Name
	groups, err := a.standardGroups(r.Context())
	if err != nil {
		return o, image, "", err
	}
	o.Standards = []int64{}
	for _, g := range groups { // só os que existem, e estão ativos
		if slices.Contains(r.PostForm["grupo"], strconv.FormatInt(g.ID, 10)) {
			o.Standards = append(o.Standards, g.ID)
		}
	}
	if e := o.Validate(image.OS); e != nil {
		return o, image, e.Error(), nil
	}
	if o.MachineID != "" { // o registro vem do formulário: só vale o de um computador do parque
		all, err := a.equipByID(r.Context())
		if err != nil {
			return o, image, "", err
		}
		if e, ok := all[o.MachineID]; ok {
			o.Previous = previousText(e)
		} else {
			o.MachineID = ""
		}
	}
	if o.Replaces != "" && o.Replaces == saved.Replaces { // o antigo já saiu do parque, e a troca continua escrita
		o.ReplacesID = saved.ReplacesID
		return o, image, "", nil
	}
	old, problem, err := a.replaced(r.Context(), o.Replaces, f("substitui-registro"))
	switch {
	case err != nil || problem != "":
		return o, image, problem, err
	case old != nil && old.ID == o.MachineID:
		return o, image, "um computador não substitui a si mesmo: o antigo é outro", nil
	case old != nil:
		takePlace(&o, *old)
	}
	return o, image, "", nil
}

// provisionAgain mostra o formulário outra vez, com o que a pessoa escreveu e o que faltou.
func (a *api) provisionAgain(w http.ResponseWriter, r *http.Request, s panel.Session, o provision.Order, action, problem string) {
	ctx := r.Context()
	all, err := a.fleetEquip(ctx)
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	assets, err := a.assetMap(ctx)
	if err != nil {
		a.internalError(w, r, "ler o patrimônio", err)
		return
	}
	title := map[bool]string{true: "Preparar um computador", false: "Alterar a ficha"}[action == provisionHref]
	v := provisionNewView{pageBase: a.baseFor(ctx, s, title, "provisionamento")}
	if v.Form, err = a.provisionForm(ctx, o, all, assets); err != nil {
		a.internalError(w, r, "montar a ficha", err)
		return
	}
	v.Form.Action, v.Form.New = action, action == provisionHref
	status := http.StatusOK
	if problem != "" {
		v.Error, status = "Nada foi gravado: "+problem+".", http.StatusUnprocessableEntity
	}
	a.render(w, r, status, "provisionamento-nova", v)
}

func provisionAudit(o provision.Order) string {
	d := fmt.Sprintf("ficha %d · %s · imagem %s", o.ID, o.Hostname, o.ImageName)
	if o.Tombo != "" {
		d += " · tombo " + o.Tombo
	}
	if o.Serial != "" {
		d += " · série " + o.Serial
	}
	if p := provisionPlace(o); p != "" {
		d += " · " + p
	}
	return texto.Clip(d, 600)
}

// parseProvisionForm: a ficha e a imagem têm textos maiores do que o formulário do login.
func parseProvisionForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return false
	}
	return true
}

// provisionCreateAction: POST /painel/provisionamento.
func (a *api) provisionCreateAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	o, image, problem, err := a.readProvision(r, provision.Order{})
	if err == nil && problem == "" && !image.Active {
		problem = "esta imagem saiu de uso; escolha outra"
	}
	if err == nil && problem == "" {
		o.CreatedAt, o.CreatedBy = a.now(), s.Username
		o.ID, err = a.store.CreateProvisionOrder(r.Context(), o, o.Reason)
		a.provisionStale()
		if errors.Is(err, store.ErrProvisionBusy) || errors.Is(err, store.ErrProvisionReplaced) {
			problem, err = err.Error(), nil
		}
	}
	if err != nil {
		a.internalError(w, r, "abrir a ficha", err)
		return
	}
	if problem != "" {
		a.provisionAgain(w, r, s, o, provisionHref, problem)
		return
	}
	a.logger.Info("ficha de provisionamento aberta", "ficha", o.ID, "machine_id", o.MachineID, "username", s.Username, "request_id", RequestID(r.Context()))
	a.audit(r, s, "provisionamento.preparar", o.MachineID, provisionAudit(o))
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=criada", http.StatusSeeOther)
}

// provisionOrder: a ficha do caminho; responde sozinha quando ela não existe.
func (a *api) provisionOrder(w http.ResponseWriter, r *http.Request) (provision.Order, bool) {
	n, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if n < 1 {
		http.NotFound(w, r)
		return provision.Order{}, false
	}
	l, err := a.store.ProvisionOrders(r.Context(), store.ProvisionFilter{ID: n})
	if err != nil {
		a.internalError(w, r, "ler a ficha", err)
		return provision.Order{}, false
	}
	if len(l) == 0 {
		http.NotFound(w, r)
		return provision.Order{}, false
	}
	return l[0], true
}

// provisionEditPage: GET /painel/provisionamento/{id}/alterar.
func (a *api) provisionEditPage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	if !o.Editable(a.now()) {
		http.Redirect(w, r, provisionPath(o.ID)+"?erro=fechada", http.StatusSeeOther)
		return
	}
	a.provisionAgain(w, r, s, o, provisionPath(o.ID), "")
}

// provisionChanges: o que mudou na ficha, para a história.
func provisionChanges(old, now provision.Order) string {
	var out []string
	for _, c := range []struct{ what, a, b string }{{"tombo", old.Tombo, now.Tombo}, {"série", old.Serial, now.Serial}, {"imagem", old.ImageName, now.ImageName}, {"nome", old.Hostname, now.Hostname},
		{"prédio", old.Building, now.Building}, {"sala", old.Room, now.Room}, {"setor", old.Unit, now.Unit}, {"quem vai usar", old.Person, now.Person}, {"chamado", old.Ticket, now.Ticket}, {"motivo", old.Reason, now.Reason}, {"no lugar do", old.Replaces, now.Replaces}} {
		if c.a != c.b {
			out = append(out, fmt.Sprintf("%s: %s → %s", c.what, dash(texto.Clip(c.a, 80)), dash(texto.Clip(c.b, 80))))
		}
	}
	if !slices.Equal(old.Standards, now.Standards) {
		out = append(out, "programas do setor")
	}
	return strings.Join(out, "; ")
}

// provisionUpdateAction: POST /painel/provisionamento/{id}.
func (a *api) provisionUpdateAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	old, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	o, image, problem, err := a.readProvision(r, old)
	o.ID, o.UpdatedAt = old.ID, a.now()
	if o.MachineID == "" && o.Tombo == old.Tombo && o.Serial == old.Serial {
		o.MachineID, o.Previous = old.MachineID, old.Previous // o mesmo computador continua ligado ao registro de antes
	}
	if err == nil && problem == "" && !image.Active && image.ID != old.ImageID {
		problem = "esta imagem saiu de uso; escolha outra"
	}
	changes := provisionChanges(old, o)
	if err == nil && problem == "" && changes != "" {
		ok, err = a.store.UpdateProvisionOrder(r.Context(), o, changes, s.Username)
		a.provisionStale()
		if errors.Is(err, store.ErrProvisionBusy) || errors.Is(err, store.ErrProvisionReplaced) {
			problem, err = err.Error(), nil
		} else if err == nil && !ok {
			http.Redirect(w, r, provisionPath(o.ID)+"?erro=fechada", http.StatusSeeOther)
			return
		}
	}
	if err != nil {
		a.internalError(w, r, "alterar a ficha", err)
		return
	}
	if problem != "" {
		a.provisionAgain(w, r, s, o, provisionPath(o.ID), problem)
		return
	}
	if changes != "" {
		a.dropMedia(r.Context(), o.ID) // o pen drive de uma autorização vencida é do computador, ou do nome, de antes
		a.audit(r, s, "provisionamento.alterar", o.MachineID, texto.Clip(fmt.Sprintf("ficha %d · %s · %s", o.ID, o.Hostname, changes), 600))
	}
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=alterada", http.StatusSeeOther)
}

// provisionCancelAction: POST /painel/provisionamento/{id}/cancelar (nota).
func (a *api) provisionCancelAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	o, ok := a.provisionOrder(w, r)
	if !ok || !parseProvisionForm(w, r) {
		return
	}
	note, refusal := missingText(r.PostFormValue("nota"), minCloseNote)
	if refusal != "" {
		http.Redirect(w, r, provisionPath(o.ID)+"?"+url.Values{"erro": {refusal}}.Encode(), http.StatusSeeOther)
		return
	}
	done, err := a.store.CancelProvisionOrder(r.Context(), o.ID, s.Username, note, a.now())
	a.provisionStale()
	if err != nil {
		a.internalError(w, r, "cancelar a ficha", err)
		return
	}
	if done {
		a.dropMedia(r.Context(), o.ID)
		a.audit(r, s, "provisionamento.cancelar", o.MachineID, texto.Clip(fmt.Sprintf("ficha %d · %s · %s", o.ID, o.Hostname, strings.Join(strings.Fields(note), " ")), 600))
	}
	http.Redirect(w, r, provisionPath(o.ID)+"?feito=cancelada", http.StatusSeeOther)
}

type provisionEventRow struct{ When, What, Detail, By string }

type provisionView struct {
	pageBase
	Row      provisionRow
	Open     bool
	Edit     bool
	Image    provision.Image
	Machine  string // o endereço da página do computador de antes
	Format   string // a folha "Antes de formatar" dele
	BIOS     *orderBIOS
	Password *orderPassword // a senha da BIOS para digitar
	Facts    []paramRow
	Target   []paramRow
	Events   []provisionEventRow
	MinNote  int
	MaxNote  int
	// A autorização: as conferências (só enquanto ela falta), e quem pode dar.
	Checks       []provisionCheck
	Warned       bool // há aviso para ler
	Blocked      bool
	CanAuthorize bool
	Authorized   bool // vale agora
	ConfirmLabel string
	Terms        []int
	Version      int64 // a ficha que a pessoa leu
	Arrival      *arrivalView
	Waiting      bool // o computador ainda não voltou
	Report       string
	Media        *mediaView // o pen drive, com a formatação autorizada
	Stage        *stageView // o último sinal da instalação
	Steps        []stepGroup
	Path         []pathStep
	Linux        bool
	Again        bool   // o pen drive ia apagar de novo, ou outro disco, e espera alguém liberar
	Failed       bool   // com Again: o instalador parou com erro depois de apagar
	Touched      bool   // cancelada: o disco pode ter sido tocado
	DiskSeen     string // com Again: o disco que ele encontrou, quando não é o esperado
	DiskKnown    string // e os que se conheciam
	ImageOld     bool   // a imagem já tem uma versão mais nova que a autorizada
	ImageRetired bool   // e a que saiu de uso depois de autorizada
	CanTick      bool
	TickBack     string
}

// orderImage: a imagem da ficha, com o que foi autorizado. Antes da autorização, e nas fichas de antes de existirem versões, a de agora.
func (a *api) orderImage(ctx context.Context, o provision.Order) (provision.Image, error) {
	images, err := a.store.ProvisionImages(ctx)
	if err != nil {
		return provision.Image{}, err
	}
	i := slices.IndexFunc(images, func(i provision.Image) bool { return i.ID == o.ImageID })
	if i < 0 {
		return provision.Image{}, fmt.Errorf("a ficha %d aponta para a imagem %d, que não existe", o.ID, o.ImageID)
	}
	if o.ImageRevision == 0 || o.ImageRevision == images[i].Revision {
		return images[i], nil
	}
	return a.imageAt(ctx, images[i], o.ImageRevision)
}

// imageAt: a imagem numa versão dela.
func (a *api) imageAt(ctx context.Context, image provision.Image, revision int) (provision.Image, error) {
	l, err := a.store.ProvisionRevisions(ctx, image.ID)
	if err != nil {
		return provision.Image{}, err
	}
	for _, r := range l {
		if r.Number == revision {
			return image.With(r), nil
		}
	}
	return provision.Image{}, fmt.Errorf("a imagem %d não tem a versão %d", image.ID, revision)
}

// provisionPage: GET /painel/provisionamento/{id}.
func (a *api) provisionPage(w http.ResponseWriter, r *http.Request) {
	o, ok := a.provisionOrder(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	v := provisionView{pageBase: a.base(r, o.Hostname, "provisionamento"), Row: a.provisionRow(o), Open: o.ClosedAt == nil, Edit: o.Editable(a.now()), MinNote: minCloseNote, MaxNote: store.MaxMissingNote,
		Path: a.orderPath(o), Linux: o.ImageOS == provision.Linux}
	var err error
	if v.Image, err = a.orderImage(ctx, o); err != nil {
		a.internalError(w, r, "ler a imagem", err)
		return
	}
	if v.Open && o.ImageRevision > 0 && o.State != provision.Installed {
		v.ImageOld, v.ImageRetired = o.ImageRevision < o.ImageLatest, !v.Image.Active
	}
	all, err := a.equipByID(ctx)
	if err != nil {
		a.internalError(w, r, "ler os computadores", err)
		return
	}
	e, known := all[o.MachineID]
	if known && o.InstalledAt == nil {
		v.Machine, v.Format = machinePath(e.ID), formatPath(e.ID)
	}
	if v.Arrival, err = a.provisionArrival(ctx, o, all, v.Admin); err != nil {
		a.internalError(w, r, "conferir o computador que voltou", err)
		return
	}
	v.Waiting = v.Open && o.InstalledAt == nil
	if v.Open {
		b, err := a.store.ProvisionPlaybook(ctx)
		if err != nil {
			a.internalError(w, r, "ler o roteiro", err)
			return
		}
		v.Steps, v.CanTick = a.stepGroups(o, b), v.Support
	}
	if o.State == provision.Installed || o.State == provision.Delivered {
		v.Report = reportPath(o.ID)
	}
	before := cmp.Or(o.Previous, "não estava no parque")
	v.Facts = params(paramRow{Label: "Tombo", Value: o.Tombo, Mono: true}, paramRow{Label: "Número de série", Value: o.Serial, Mono: true}, paramRow{Label: "Modelo", Value: texto.Model(e.Manufacturer, e.Model)},
		paramRow{Label: "Antes", Value: before}, paramRow{Label: "Onde está hoje", Value: e.localText()})
	v.Target = params(paramRow{Label: "Nome na rede", Value: o.Hostname, Mono: true}, paramRow{Label: "Setor", Value: o.Unit}, paramRow{Label: "Sala", Value: texto.PlaceName(o.Room)},
		paramRow{Label: "Prédio", Value: texto.PlaceName(o.Building)}, paramRow{Label: "Quem vai usar", Value: o.Person}, paramRow{Label: "No lugar do", Value: o.Replaces}, paramRow{Label: "Chamado", Value: o.Ticket}, paramRow{Label: "Motivo", Value: o.Reason})
	if len(o.Standards) > 0 {
		groups, err := a.standardGroups(ctx)
		if err != nil {
			a.internalError(w, r, "ler a Padronização", err)
			return
		}
		if n := groupNames(groups, o.Standards); n != "" {
			v.Target = append(v.Target, paramRow{Label: "Programas do setor", Value: n})
		}
	}
	v.Authorized = (o.State == provision.Authorized || o.State == provision.Installing) && !v.Edit
	if o.StageAt != nil && v.Authorized {
		v.Stage = &stageView{Text: provision.StageLabel(o.Stage), When: ago(a.now().Sub(*o.StageAt)), Bad: o.Stage == provision.StageWrong || o.Stage == provision.StageHalted, Again: provision.Held(o.Stage) || o.Stage == provision.StageDenied,
			Quiet: a.provisionQuiet(o), Copied: o.Stage == provision.StageCopied, Failed: o.Stage == provision.StageFailed}
	}
	v.Failed = o.Stage == provision.StageFailed && o.WipeAt != nil
	if v.Again = (provision.Held(o.Stage) || v.Failed) && o.MayFormat(a.now()); v.Again {
		_, v.ConfirmLabel = confirmText(o)
		if o.Stage == provision.StageDisk && o.DiskSeen != nil {
			v.DiskSeen, v.DiskKnown = cmp.Or(o.DiskSeen.String(), "o pen drive não soube dizer"), diskNames(o.Disks)
		}
	}
	if v.Authorized && v.Support {
		v.Media = a.mediaView(o, v.Image)
		_, v.ConfirmLabel = confirmText(o)
		if known && o.InstalledAt == nil {
			if v.BIOS, err = a.orderBIOSView(ctx, e.ID, v.Admin); err != nil {
				a.internalError(w, r, "ler a BIOS", err)
				return
			}
		}
	}
	if v.Support && !v.Edit {
		if v.Password, err = a.orderPasswordView(ctx, o); err != nil {
			a.internalError(w, r, "ler a senha da ficha", err)
			return
		}
	}
	if v.Edit {
		if v.Checks, err = a.provisionChecks(ctx, o); err != nil {
			a.internalError(w, r, "conferir o computador", err)
			return
		}
		for _, c := range v.Checks {
			v.Warned, v.Blocked = v.Warned || c.Level == checkWarn, v.Blocked || c.Level == checkBlock
		}
		v.CanAuthorize, v.Terms, v.Version = a.mayAuthorizeFormat(v.Session.Role), provision.Terms, o.UpdatedAt.UnixMicro()
		_, v.ConfirmLabel = confirmText(o)
	}
	events, err := a.store.ProvisionEvents(ctx, o.ID)
	if err != nil {
		a.internalError(w, r, "ler a história da ficha", err)
		return
	}
	if o.State == provision.Canceled {
		v.Touched = provision.Touched(events)
	}
	for _, ev := range slices.Backward(events) {
		if v.Stage != nil && (v.Stage.Failed || v.Stage.Bad) && ev.Kind == provision.EventStage+o.Stage {
			v.Stage.Why = ev.Detail
			break
		}
	}
	for _, ev := range events {
		v.Events = append(v.Events, provisionEventRow{a.stamp(ev.At), provision.EventLabel(ev.Kind), ev.Detail, cmp.Or(ev.By, "patchd")})
	}
	switch q := r.URL.Query(); {
	case q.Get("erro") == "fechada":
		v.Error = "Nada mudou: a ficha já passou do ponto de alterar. Cancele e abra outra, se for o caso."
	case q.Get("erro") != "":
		v.Error = "Nada mudou: " + shortError(q.Get("erro"), 200) + "."
	case q.Get("feito") == "bios" && v.Authorized:
		v.Flash = "Pedido feito. O computador libera o pen drive no próximo contato, e isso vale quando ele reiniciar."
	case q.Get("feito") == "criada":
		v.Flash = "Ficha pronta. Falta autorizar a formatação."
	case q.Get("feito") == "passos":
		v.Flash = "Roteiro gravado."
	case q.Get("feito") == "alterada":
		v.Flash = "Ficha gravada."
	case q.Get("feito") == "liberada":
		v.Flash = "Liberado: o pen drive que está esperando segue sozinho em alguns segundos, e apaga o computador."
	case q.Get("feito") == "autorizada" && v.Authorized:
		v.Flash = "Formatação autorizada até " + v.Row.Expires + "."
	case q.Get("feito") == "pronto" && v.Arrival != nil:
		v.Flash = "Computador ligado à ficha."
	case q.Get("feito") == "desautorizada" && v.Edit:
		v.Flash = "Autorização desfeita: este computador não pode ser formatado."
	case q.Get("feito") == "troca":
		v.Flash = "Este computador já está sendo trocado: é esta ficha."
	case q.Get("feito") == "ja":
		v.Flash = "Este computador já tem uma ficha aberta: é esta."
	case q.Get("feito") == "cancelada" && !v.Open:
		v.Flash = "Ficha cancelada. O computador pode entrar em outra."
	}
	a.render(w, r, http.StatusOK, "provisionamento-ficha", v)
}

// --- As imagens -------------------------------------------------------------------------

type imageRow struct {
	provision.Image
	KindText, OSText, Changed, Href string
	Known                           string // o que a mídia diz dela, numa linha
}

type imagesView struct {
	pageBase
	Rows     []imageRow
	Form     *imageForm
	Versions []imageVersion // da que se altera, da mais nova para a mais antiga
}

type imageVersion struct {
	Number  int
	When    string
	By      string
	Changes []string // em relação à anterior
	Now     bool
	Back    string // para onde vai o "usar esta de novo"
}

type imageForm struct {
	provision.Image
	Kinds                []struct{ ID, OS, Label string }
	Products             []provision.Product
	Languages, Keyboards []struct{ ID, Label string }
}

// Within: as imagens que a mídia diz ter, para escolher pelo nome.
func (f imageForm) Within() []provision.MediaImage {
	m, _ := provision.ReadMedia(f.Media)
	return m.Images
}

// Known: o que a mídia diz dela, numa linha.
func (f imageForm) Known() string { return mediaLine(f.Media) }

func mediaLine(s string) string {
	if m, err := provision.ReadMedia(s); err == nil {
		return m.String()
	}
	return ""
}

func osLabel(os string) string {
	return map[string]string{provision.Windows: "Windows", provision.Linux: "Linux"}[os]
}

func (a *api) imagesView(r *http.Request, s panel.Session) (imagesView, error) {
	v := imagesView{pageBase: a.baseFor(r.Context(), s, "Imagens de instalação", "provisionamento")}
	l, err := a.store.ProvisionImages(r.Context())
	for _, i := range l {
		v.Rows = append(v.Rows, imageRow{i, provision.KindLabel(i.Kind), osLabel(i.OS), a.stamp(i.UpdatedAt), fmt.Sprintf("%s/%d", imagesHref, i.ID), mediaLine(i.Media)})
	}
	if v.Admin {
		v.Form = &imageForm{Image: provision.Image{OS: provision.Windows, Kind: provision.KindWindows, Arch: "amd64", Active: true}, Kinds: provision.Kinds, Products: provision.Products, Languages: winmedia.Languages, Keyboards: winmedia.Keyboards}
	}
	return v, err
}

// imagesPage: GET /painel/imagens.
func (a *api) imagesPage(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	v, err := a.imagesView(r, s)
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	if r.URL.Query().Get("feito") == "gravada" {
		v.Flash = "Imagem gravada."
	}
	switch isNew := r.URL.Query().Get("nova") == "1"; {
	case isNew && v.Admin:
		v.Title, v.Rows = "Cadastrar uma imagem", nil
	case len(v.Rows) > 0:
		v.Form = nil // com alguma cadastrada, a página é a lista; o formulário tem a dele
	}
	a.render(w, r, http.StatusOK, "imagens", v)
}

// imagePage: GET /painel/imagens/{id}, para alterar.
func (a *api) imagePage(w http.ResponseWriter, r *http.Request, s panel.Session) {
	v, err := a.imagesView(r, s)
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	for _, i := range v.Rows {
		if strconv.FormatInt(i.ID, 10) == r.PathValue("id") {
			v.Title, v.Rows, v.Form.Image = "Alterar "+i.Name, nil, i.Image
			if v.Versions, err = a.imageVersions(r.Context(), i.Image); err != nil {
				a.internalError(w, r, "ler as versões da imagem", err)
				return
			}
			switch r.URL.Query().Get("feito") {
			case "voltou":
				v.Flash = "Pronto. As próximas fichas usam esta revisão; as que já estavam autorizadas continuam com a delas."
			case "igual":
				v.Flash = "Nada mudou: a imagem já está igual a essa revisão."
			}
			a.render(w, r, http.StatusOK, "imagens", v)
			return
		}
	}
	http.NotFound(w, r)
}

func (a *api) imageVersions(ctx context.Context, i provision.Image) (out []imageVersion, err error) {
	l, err := a.store.ProvisionRevisions(ctx, i.ID)
	for n, x := range l {
		v := imageVersion{Number: x.Number, When: a.stamp(x.At), By: x.By, Now: x.Number == i.Revision, Back: fmt.Sprintf("%s/%d/voltar", imagesHref, i.ID)}
		if n+1 < len(l) {
			v.Changes = x.Content.Changes(l[n+1].Content)
		}
		out = append(out, v)
	}
	return out, err
}

// imageBackAction: POST /painel/imagens/{id}/voltar (versao): a imagem volta a ser o que era, numa versão nova. As fichas autorizadas não mudam.
func (a *api) imageBackAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	number, _ := strconv.Atoi(r.PostFormValue("versao"))
	images, err := a.store.ProvisionImages(r.Context())
	if err != nil {
		a.internalError(w, r, "ler as imagens", err)
		return
	}
	n := slices.IndexFunc(images, func(i provision.Image) bool { return i.ID == id })
	if n < 0 || number < 1 || number > images[n].Revision {
		http.NotFound(w, r)
		return
	}
	now := images[n]
	old, err := a.imageAt(r.Context(), now, number)
	if err != nil {
		a.internalError(w, r, "ler a versão da imagem", err)
		return
	}
	back := func(done string) {
		http.Redirect(w, r, fmt.Sprintf("%s/%d?feito=%s#versoes", imagesHref, id, done), http.StatusSeeOther)
	}
	if old.Content() == now.Content() {
		back("igual")
		return
	}
	if old.Validate() != nil {
		old.Media = "" // o que se colou é da mídia de agora, e não da de antes
	}
	problem := ""
	if err := errors.Join(old.Validate(), checkImageAnswer(old)); err != nil { // as regras podem ter mudado desde então
		problem = strings.ReplaceAll(err.Error(), "\n", "; ")
	} else {
		old.UpdatedAt, old.UpdatedBy = a.now(), s.Username
		if _, _, err = a.store.SaveProvisionImage(r.Context(), old); errors.Is(err, store.ErrProvisionName) {
			problem = err.Error()
		} else if err != nil {
			a.internalError(w, r, "gravar a imagem", err)
			return
		}
	}
	if problem != "" {
		http.Error(w, "Nada mudou: "+problem+".", http.StatusUnprocessableEntity)
		return
	}
	a.audit(r, s, "provisionamento.imagem", strconv.FormatInt(id, 10), texto.Clip(fmt.Sprintf("%s · voltou à revisão %d", old.Name, number), 600))
	back("voltou")
}

// imageSaveAction: POST /painel/imagens (id: a que se altera; vazio, uma nova).
func (a *api) imageSaveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if !parseProvisionForm(w, r) {
		return
	}
	f := r.PostFormValue
	i := provision.Image{Name: f("nome"), Kind: f("instalador"), Product: f("produto"), OS: f("sistema"), Version: f("versao"), Edition: f("edicao"), Arch: f("arquitetura"), Source: f("origem"), SHA256: f("sha256"), Media: f("diz"), Notes: f("notas"),
		Active: f("em-uso") == "sim", UpdatedAt: a.now(), UpdatedBy: s.Username,
		Answer: provision.Answer{Language: f("idioma"), Keyboard: f("teclado"), Account: f("conta"), KMS: f("kms") == "sim", Own: f("midia") == "propria", Mirror: provision.Line(f("espelho")), Domain: strings.ToLower(provision.Line(f("dominio"))), Unit: provision.Line(f("ou"))}}
	i.ID, _ = strconv.ParseInt(f("id"), 10, 64)
	isNew := i.ID == 0
	if os := provision.KindOS(i.Kind); os != "" {
		i.OS = os // só "outra ferramenta" pergunta o sistema
	}
	if !installers[i.Kind].domain {
		i.Answer.KMS, i.Answer.Own, i.Answer.Domain, i.Answer.Unit = false, false, "", "" // só do Windows: a tela esconde esses campos nos outros
	}
	if installers[i.Kind].goos != "linux" {
		i.Answer.Mirror = ""
	}
	if i.Answer.Own {
		i.Answer.Index = 1
		if n := strings.TrimSpace(f("indice")); n != "" {
			i.Answer.Index, _ = strconv.Atoi(n) // o que não é número vira zero, e a conferência recusa
		}
	}
	i.Normalize()
	problem := ""
	if err := errors.Join(i.Validate(), checkImageAnswer(i)); err != nil {
		problem = strings.ReplaceAll(err.Error(), "\n", "; ")
	} else {
		id, ok, err := a.store.SaveProvisionImage(r.Context(), i)
		switch {
		case errors.Is(err, store.ErrProvisionName):
			problem = err.Error()
		case err != nil:
			a.internalError(w, r, "gravar a imagem", err)
			return
		case !ok:
			http.NotFound(w, r)
			return
		}
		i.ID = id
	}
	if problem != "" {
		v, err := a.imagesView(r, s)
		if err != nil {
			a.internalError(w, r, "ler as imagens", err)
			return
		}
		v.Rows = nil
		v.Form.Image, v.Error = i, "Nada foi gravado: "+problem+"."
		a.render(w, r, http.StatusUnprocessableEntity, "imagens", v)
		return
	}
	d := fmt.Sprintf("%s · %s · %s", map[bool]string{true: "nova", false: "alterada"}[isNew], i.Name, provision.KindLabel(i.Kind))
	if !i.Active {
		d += " · fora de uso"
	}
	a.audit(r, s, "provisionamento.imagem", strconv.FormatInt(i.ID, 10), texto.Clip(d, 600))
	http.Redirect(w, r, imagesHref+"?feito=gravada", http.StatusSeeOther)
}

// checkImageAnswer confere o que a imagem responde ao instalador. Um engano aqui só apareceria com o computador já apagado.
func checkImageAnswer(i provision.Image) error {
	known := func(l []struct{ ID, Label string }, id string) bool {
		return id == "" || slices.ContainsFunc(l, func(x struct{ ID, Label string }) bool { return x.ID == id })
	}
	switch {
	case !known(winmedia.Languages, i.Answer.Language):
		return errors.New("escolha o idioma da lista")
	case !known(winmedia.Keyboards, i.Answer.Keyboard):
		return errors.New("escolha o teclado da lista")
	}
	in, ours := installers[i.Kind]
	if i.Answer.Domain != "" && !in.domain {
		return errors.New("o pen drive só põe no domínio o Windows: no Linux, deixe o domínio em branco e escreva o passo no roteiro da casa")
	}
	if !ours { // outra ferramenta: o patchd não escreve a resposta
		return winmedia.CheckAccount(i.Answer.Account)
	}
	return in.check(i)
}

func errNoVolumeKey(edition string) error {
	return fmt.Errorf("não conheço a chave de volume da edição %q: escreva-a como no instalador (Windows 11 Pro, Windows 11 Enterprise), ou desmarque a ativação por volume", edition)
}

func init() {
	template.Must(pages.New("provisionamento").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "inicio")}}
<header class="pv-hero">
<div><h1>{{.Title}}</h1>
{{if and .Support .Images}}
<p>Prepare um computador ou acompanhe uma ficha até a entrega.</p>
<div class="pv-start">
<form class="pv-preparar" method="get" action="/painel/provisionamento/nova">
<label class="sr" for="pv-q">Preparar um computador pelo tombo, número de série ou nome</label>
` + ui.IcBusca + `
<input type="search" id="pv-q" name="q" maxlength="120" required autocomplete="off" spellcheck="false" placeholder="Tombo, série ou nome">
<button type="submit">Continuar</button></form>
<a href="/painel/provisionamento/lote">` + ui.IcInventario + `Preparar vários</a></div>
{{else}}<p>Acompanhe a preparação dos computadores, da autorização à entrega.</p>{{end}}
</div>{{template "pv-desenho"}}</header>
{{if and .Support (not .Images)}}<div class="card pv-comeco"><h2>Para começar</h2><ol class="pv-guia"><li><b>Cadastre a imagem</b> que vocês usam: o Windows, o Linux, ou os dois.{{if .Admin}} <a class="btn pv-principal" href="/painel/imagens">Cadastrar a primeira</a>{{else}} Quem cadastra é o administrador do painel.{{end}}</li><li><b>Prepare um computador</b> pelo tombo, pela série ou pelo nome. O patchd completa o que já sabe.</li><li><b>Autorize e instale</b> com o pen drive que a ficha dá. O computador volta sozinho, e você confere e entrega.</li></ol></div>{{end}}
{{if .Total}}<nav class="pv-funil" aria-label="Filtrar computadores por etapa">{{range .Stages}}<div class="pv-etapa{{if .On}} ativa{{end}}{{if not .N}} vazia{{end}}"><a class="pv-etapa-link" href="/painel/provisionamento{{if not .On}}?etapa={{.ID}}{{end}}"{{if .On}} aria-current="true"{{end}}><span class="pv-ic">{{.Icon}}</span><span class="pv-num">{{.N}}</span><span class="pv-rot">{{.Label}}</span>{{if .Alerts}}<span class="pv-alerta">{{if eq .Alerts 1}}1 pede atenção{{else}}{{.Alerts}} pedem atenção{{end}}</span>{{else}}<span class="pv-dica">{{.Hint}}</span>{{end}}</a></div>{{end}}</nav>
<div class="card"><div class="card-cab"><h2>{{if .Stage}}{{range .Stages}}{{if .On}}{{.Label}}{{end}}{{end}}{{else}}Em andamento{{end}} <span class="muted">({{len .Open}})</span></h2><div class="maq-acoes">
{{if .Stage}}<a class="btn sec" href="/painel/provisionamento">Ver todos</a>{{else}}<a class="btn sec" href="/painel/provisionamento/etiquetas">Etiquetas</a>{{end}}
{{range .Stages}}{{if or (not $.Stage) .On}}{{with .Act}}<a class="btn" href="{{.Href}}">{{.Label}}</a>{{end}}{{end}}{{end}}
</div></div>
{{if .Open}}<ul class="pv-lista">{{range .Open}}{{template "pv-linha" .}}{{end}}</ul>{{else}}<p class="vazio"><strong>Nenhum computador nesta etapa.</strong><a href="/painel/provisionamento">Ver todos os que estão em andamento</a></p>{{end}}</div>
{{else if or .Images (not .Support)}}<div class="card"><p class="vazio"><strong>Nenhum computador em andamento</strong>Os que estão para formatar ou entregar aparecem aqui, cada um com o próximo passo.</p></div>{{end}}
{{if .StillInUse}}<div class="card" id="trocados"><div class="card-cab"><h2>Trocados, e ainda em uso <span class="muted">({{len .StillInUse}})</span></h2></div><p class="muted">A pessoa já recebeu o novo, e o antigo continua ligado na rede. Falta recolher, ou alguém o está usando.</p><div class="tabela"><table><thead><tr><th>O antigo</th><th>Trocado por</th><th>Visto</th><th>Quem usa</th></tr></thead><tbody>
{{$s := .Support}}{{range .StillInUse}}<tr><td><a href="{{.Href}}">{{.Name}}</a>{{if $s}}<br><small><a href="{{.Prepare}}">Preparar para outra pessoa</a></small>{{end}}</td><td><a href="{{.NewHref}}">{{.New}}</a><br><small class="muted">em {{.When}}</small></td><td class="nowrap">{{.Seen}}</td><td>{{if .Who}}{{.Who}}{{else}}<span class="muted">—</span>{{end}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{if .Closed}}<div class="card"><div class="card-cab"><h2>Últimas encerradas</h2><a class="btn sec" href="/painel/provisionamento/historico">Histórico completo</a></div><ul class="pv-fim">{{range .Closed}}<li><a href="{{.Href}}">{{.Hostname}}</a><span class="nivel-pill {{.Class}}">{{.StateText}}</span><span class="pv-para">{{with .Delivery}}{{if .To}}a {{.To}}{{end}}{{end}}{{if and .Delivery .Place}} · {{end}}{{.Place}}</span><small class="muted">{{.Closed}} · {{.ClosedBy}}</small></li>{{end}}</ul></div>{{end}}
</div>{{template "fim"}}`))

	template.Must(pages.New("prov-busca").Parse(`{{define "prov-busca"}}<form class="busca" method="get" action="/painel/provisionamento/nova">{{if .SwapID}}<input type="hidden" name="substitui" value="{{.SwapID}}">{{end}}<label class="sr" for="prov-q">Tombo, número de série ou nome do computador{{if .SwapID}} novo{{end}}</label><input type="search" id="prov-q" name="q" value="{{.Q}}" maxlength="120" required autocapitalize="characters" autocomplete="off" spellcheck="false" placeholder="Tombo, número de série ou nome"{{if not .Hits}} autofocus{{end}}><button type="submit">Continuar</button></form>{{end}}`))

	template.Must(pages.New("provisionamento-nova").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "inicio")}}
<header class="pv-cab"><div class="maq-id"><h1>{{.Title}}</h1>{{if .SwapID}}<p class="muted">Sai o {{.Swap}}.</p>{{else if .Form}}<p class="muted">Confira o equipamento, o sistema e o destino. A autorização para formatar é uma etapa separada.</p>{{end}}</div></header>
{{if .NoImage}}<div class="card"><p class="vazio"><strong>Falta a imagem de instalação.</strong>{{if .Admin}}Diga o que vocês usam para instalar o Windows ou o Linux, e depois prepare o computador. <a href="/painel/imagens?nova=1">Cadastrar uma imagem</a>{{else}}Quem cadastra é o administrador do painel.{{end}}</p></div>
{{else if .Hits}}<div class="card"><div class="card-cab"><h2>Qual destes?</h2><span class="muted">Combinam com “{{.Q}}”{{if .More}}. São os primeiros: escreva mais para achar o certo{{end}}</span></div>
<ul class="pv-lista pv-achados">{{range .Hits}}<li class="pv-item">{{template "pv-sistema" .Linux}}<div class="pv-quem"><a href="{{.Href}}">{{if .Name}}{{.Name}}{{else}}{{.ID}}{{end}}</a><small class="muted">{{if .Asset.Tombo}}tombo {{.Asset.Tombo}}{{if .Serial}} · {{end}}{{end}}{{if .Serial}}série {{.Serial}}{{end}}</small></div><div class="pv-para"><span>{{.Local}}</span>{{if .Who}}<small class="muted">{{.Who}}</small>{{end}}</div><div class="pv-fazer"><a class="btn sec" href="{{.Href}}" aria-label="Escolher {{if .Name}}{{.Name}}{{else}}{{.ID}}{{end}}">É este</a></div></li>{{end}}</ul></div>
<div class="card"><h2>Nenhum deles?</h2>{{template "prov-busca" .}}</div>
{{else if .Form}}{{if .Swap}}<p class="aviso ok" id="troca">No lugar do {{.Swap}}. O destino e quem usa vieram dele; confira.</p>{{end}}{{if .Unknown}}<p class="aviso atencao">“{{.Q}}” não está no parque nem no patrimônio. Confira se foi escrito certo; se for um computador novo, preencha o que falta.</p>{{end}}{{if .Note}}<p class="aviso ok">{{.Note}}</p>{{end}}
{{with .Form}}<form class="formulario pv-ficha" method="post" action="{{.Action}}">{{if .MachineID}}<input type="hidden" name="maquina" value="{{.MachineID}}">{{end}}
<section class="card"><h2>O computador</h2>{{if .Known}}<p class="muted">{{.Known}}</p>{{end}}
<div class="pv-campos"><div class="campo"><label for="pv-tombo">Tombo</label><input type="text" id="pv-tombo" name="tombo" inputmode="numeric" maxlength="20" value="{{.Tombo}}"><small class="muted">O da plaqueta do patrimônio.</small></div>
<div class="campo"><label for="pv-serie">Número de série</label><input type="text" id="pv-serie" name="serie" maxlength="120" autocapitalize="characters" spellcheck="false" value="{{.Serial}}"><small class="muted">O da etiqueta do fabricante. É por ela que o patchd o reconhece quando ele volta; sem ela, o nome precisa ter o tombo.</small></div></div></section>
<section class="card"><h2>O que instalar</h2>
{{$sel := .ImageID}}{{$why := .Why}}{{if .ManyImages}}<div class="campo"><label for="pv-imagem">Imagem</label><select id="pv-imagem" name="imagem" required><option value="">Escolha</option>{{range .Images}}<option value="{{.ID}}"{{if eq .ID $sel}} selected{{end}}>{{.Name}}{{if not .Active}} (fora de uso){{end}}</option>{{end}}</select>{{if .Why}}<small class="muted">Sugestão: {{.Why}}.</small>{{end}}</div>
{{else}}<fieldset class="escolhas pv-imagens"><legend>Imagem</legend>{{range .Images}}<label class="opcao"><input type="radio" name="imagem" value="{{.ID}}" required{{if eq .ID $sel}} checked{{end}}>{{template "pv-sistema" (eq .OS "linux")}}<span><b>{{.Name}}</b>{{if not .Active}}<small>fora de uso</small>{{else if and $why (eq .ID $sel)}}<small class="pv-sugere">Sugestão: {{$why}}</small>{{end}}<small>{{if .Version}}versão {{.Version}}{{end}}{{if and .Version .Edition}} · {{end}}{{.Edition}}</small></span></label>
{{end}}</fieldset>{{end}}
<div class="campo pv-nome"><label for="pv-nome">Nome na rede</label><input type="text" id="pv-nome" name="nome" maxlength="63" required autocapitalize="characters" spellcheck="false" value="{{.Hostname}}"><small class="muted">No Windows, até 15 caracteres. Letras sem acento, números e hífen.</small></div>
{{if .Groups}}<fieldset class="escolhas pv-grupos"><legend>Os programas do setor</legend>{{range .Groups}}<label class="opcao"><input type="checkbox" name="grupo" value="{{.ID}}"{{if .On}} checked{{end}}><span>{{.Name}}{{with .About}}<small>{{.}}</small>{{end}}</span></label>
{{end}}</fieldset><p class="muted">São os grupos da Padronização: assim que ele voltar, o agente instala o que eles pedem.</p>{{end}}</section>
<section class="card"><h2>Para onde ele vai</h2>
<div class="pv-campos dois"><div class="campo"><label for="pv-setor">Setor</label><input type="text" id="pv-setor" name="setor" list="pv-setores" maxlength="200" value="{{.Unit}}"><datalist id="pv-setores">{{range .Units}}<option value="{{.}}"></option>{{end}}</datalist></div>
<div class="campo"><label for="pv-pessoa">Quem vai usar</label><input type="text" id="pv-pessoa" name="pessoa" maxlength="120" value="{{.Person}}"></div>
<div class="campo"><label for="pv-sala">Sala</label><input type="text" id="pv-sala" name="sala" maxlength="200" value="{{.Room}}"></div>
<div class="campo"><label for="pv-predio">Prédio</label><input type="text" id="pv-predio" name="predio" list="pv-predios" maxlength="200" value="{{.Building}}"><datalist id="pv-predios">{{range .Places}}<option value="{{.}}"></option>{{end}}</datalist></div></div>
<details class="pv-mais"{{if .HasExtras}} open{{end}}><summary>Troca, chamado e motivo (opcional)</summary>
<div class="pv-campos"><div class="campo"><label for="pv-substitui">No lugar de qual computador</label><input type="text" id="pv-substitui" name="substitui" maxlength="400" autocapitalize="characters" spellcheck="false" value="{{.Old}}">{{if .ReplacesID}}<input type="hidden" name="substitui-registro" value="{{.ReplacesID}}">{{end}}<small class="muted">Só na troca: o tombo, a série ou o nome do antigo. O setor, a sala e a pessoa que ficarem em branco vêm dele, e a entrega compara os dois.</small></div>
<div class="campo"><label for="pv-chamado">Chamado</label><input type="text" id="pv-chamado" name="chamado" maxlength="60" value="{{.Ticket}}"><small class="muted">O número no sistema de chamados, se houver.</small></div></div>
<div class="campo"><label for="pv-motivo">Motivo</label><textarea id="pv-motivo" name="motivo" rows="2" maxlength="500" placeholder="Ex.: disco trocado; computador novo para quem chegou. Não escreva senhas.">{{.Reason}}</textarea></div></details></section>
<div class="pv-gravar"><button type="submit">{{if .New}}Abrir a ficha{{else}}Salvar{{end}}</button> <a href="{{.Action}}">Voltar sem gravar</a>{{if .New}}<span class="muted">Nada é apagado: depois, alguém confere e autoriza a formatação.</span>{{end}}</div></form>{{end}}
{{else}}<div class="card pv-achar"><h2>{{if .SwapID}}Qual computador vai no lugar dele?{{else}}Qual computador?{{end}}</h2>{{template "prov-busca" .}}
<ul class="pv-tipos"><li><b>Já está no parque</b><span>O que o patchd sabe dele vem preenchido: a série, o setor, a sala e quem usa.</span></li><li><b>Só no patrimônio</b><span>O tombo está na plaqueta. O lugar vem do cadastro; falta a série da etiqueta.</span></li><li><b>Novo, ainda na caixa</b><span>Escreva a série da etiqueta do fabricante, ou o tombo que ele vai receber.</span></li></ul></div>
{{if not .SwapID}}<p class="muted">Chegaram muitos? <a href="/painel/provisionamento/lote">Prepare vários por planilha</a>.</p>{{end}}{{end}}
</div>{{template "fim"}}`))

	template.Must(pages.New("provisionamento-ficha").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "inicio")}}
<header class="pv-cab">{{template "pv-sistema" .Linux}}<div class="maq-id"><h1>{{.Row.Hostname}} <span class="nivel-pill {{.Row.Class}}">{{.Row.StateText}}</span></h1>
<p class="muted">{{.Row.ImageName}}{{with .Row.Place}} · {{.}}{{end}}{{with .Row.Person}} · {{.}}{{end}}</p></div><div class="maq-acoes">{{if and .Support .Edit}}<a class="btn" href="{{.Row.Href}}/alterar">Alterar</a>{{end}}{{if .Open}}<a class="btn" href="/painel/provisionamento/etiquetas?ficha={{.Row.ID}}">Etiqueta</a>{{end}}{{if and .Support .Open}}<a class="btn" href="{{.Row.Href}}/simular">Simular o pen drive</a>{{end}}{{if .Machine}}<a class="btn" href="{{.Machine}}">Página do computador</a>{{end}}</div></header>
{{template "pv-trilha" .Path}}
<div class="pv-duas"><div class="pv-principal-col">
{{if not .Open}}<div class="card pv-agora" id="encerrada"><p class="pv-vez">{{if eq .Row.State "cancelada"}}Cancelada{{else}}Entregue{{end}} em {{.Row.Closed}} por {{.Row.ClosedBy}}{{with .Row.Delivery}}, a {{.To}}{{end}}</p>{{with .Row.CloseNote}}<p>{{.}}</p>{{end}}{{if eq .Row.State "cancelada"}}<p class="aviso {{if .Touched}}atencao{{else}}ok{{end}}" id="disco-cancelado">{{if .Touched}}A instalação já tinha começado: o disco pode ter ficado pela metade. Antes de usar o computador, confira se ele liga.{{else}}Nenhum sinal de que a instalação tenha começado: até onde o patchd sabe, o disco ficou como estava.{{end}}</p>{{end}}{{if .Report}}<p class="acoes"><a class="btn pv-principal" href="{{.Report}}">Relatório de entrega</a></p>{{end}}</div>{{end}}
{{if .Again}}<div class="card pv-agora pv-atencao" id="liberar"><p class="pv-vez">Alguém precisa ver</p><div class="pv-titulo"><h2>{{if .DiskSeen}}O disco não é o que se esperava{{else if .Failed}}O instalador parou com erro{{else}}O pen drive ia apagar o computador outra vez{{end}}</h2></div>
{{if .DiskSeen}}<p>O pen drive parou, e nada foi apagado. Ele encontrou: <b>{{.DiskSeen}}</b>.{{with .DiskKnown}} O patchd conhecia neste computador: <b>{{.}}</b>.{{end}}</p>
<p>Se o disco foi trocado de propósito, e não há nada nele para guardar, libere. Se ninguém trocou, confira se é mesmo o computador desta ficha.</p>
{{else if .Failed}}<p>O disco pode estar pela metade: o computador não liga até a instalação terminar. Resolva o que o instalador diz abaixo e libere: o mesmo pen drive começa de novo.</p>
{{else}}<p>Ele parou, e o disco ficou como estava. Quase sempre é o pen drive esquecido no computador: <b>tire-o e ligue de novo</b>. Se a instalação foi interrompida, ou se é para refazer, libere.</p>{{end}}
{{if .Support}}<form class="formulario separado" method="post" action="{{.Row.Href}}/liberar"><div class="campo"><label for="pv-libera">Para apagar {{if .DiskSeen}}este disco{{else}}e instalar de novo{{end}}, escreva o {{.ConfirmLabel}} do computador</label><input type="text" id="pv-libera" name="confirma" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="120" required></div>
<p class="acoes"><button class="perigo" type="submit">Liberar para apagar {{if .DiskSeen}}este disco{{else}}outra vez{{end}}</button></p></form>{{end}}</div>{{end}}
{{if .Authorized}}<div class="card pv-agora{{with .Stage}}{{if or .Bad .Quiet .Again .Failed}} pv-atencao{{end}}{{end}}" id="formatar"><p class="pv-vez">{{if .Stage}}{{if or .Stage.Bad .Stage.Again .Stage.Failed}}Alguém precisa ver{{else if .Stage.Quiet}}Alguém precisa ver{{else}}É só esperar{{end}}{{else}}É a vez do técnico{{end}}</p><div class="pv-titulo"><h2>{{if eq .Row.State "instalando"}}Instalando{{else}}Pode formatar{{end}}</h2><span class="muted">até {{.Row.Expires}}, autorizado por {{.Row.AuthorizedBy}}</span></div>
{{if .ImageRetired}}<p class="aviso atencao">A imagem saiu de uso depois da autorização. Se não é para instalá-la, desfaça a autorização e escolha outra.</p>{{else if .ImageOld}}<p class="aviso atencao" id="imagem-mudou">A imagem mudou depois da autorização. Esta ficha continua com a revisão {{.Row.ImageRevision}}; para usar a {{.Row.ImageLatest}}, desfaça a autorização e autorize de novo.</p>{{end}}
{{with .Stage}}<p class="aviso {{if or .Bad .Quiet .Again .Failed}}atencao{{else}}ok{{end}}" id="etapa"><b>{{.Text}}</b> {{.When}}.{{if .Failed}} O disco pode estar pela metade.{{with .Why}} O que ele escreveu: <span class="pv-caminho">{{.}}</span>{{end}}{{else if .Again}} Desta vez, nada foi apagado.{{else if .Bad}} Nada foi apagado.{{with .Why}} Ele disse: <span class="pv-caminho">{{.}}</span>{{end}}{{else if .Quiet}} Faz tempo que ele não dá sinal: veja se a instalação parou numa pergunta.{{else if .Copied}} Falta a primeira partida, em que o agente se instala; a ficha percebe sozinha.{{else}} O próximo sinal vem quando o sistema estiver no disco.{{end}}</p>{{end}}
{{if and .Stage (not .Stage.Bad)}}<details class="pv-mais"><summary>Os passos e o pen drive, outra vez</summary>{{template "pv-formatar" .}}</details>{{else}}{{template "pv-formatar" .}}{{end}}</div>{{end}}
{{with .Arrival}}<div class="card{{if $.Open}} pv-agora{{end}}" id="volta">{{if $.Open}}<p class="pv-vez">É a vez de quem entrega</p>{{end}}<div class="pv-titulo"><h2>O computador voltou</h2><span class="muted">{{.When}}</span></div>
{{if .Notes}}<ul class="pv-checks">{{range .Notes}}<li class="n-{{.Level}}">{{template "pv-nivel" .Level}}<span><b>{{.Label}}</b> {{.Text}}</span></li>{{end}}</ul>{{end}}<dl class="dados"><dt>Nome na rede</dt><dd><code>{{.Name}}</code></dd>{{if .OS}}<dt>Sistema</dt><dd>{{.OS}}</dd>{{end}}{{if .Seen}}<dt>Último contato</dt><dd>{{.Seen}}</dd>{{end}}</dl>
<p class="acoes">{{if and $.Report $.Open}}<a class="btn pv-principal" href="{{$.Report}}">Conferir e entregar</a>{{end}}{{if .Href}}<a class="btn" href="{{.Href}}">Página do computador</a>{{end}}</p>
{{if .Merge}}<p class="muted">O registro de antes de formatar continua no parque, parado. <a href="{{.Merge}}">Incorpore-o ao novo</a> para manter a história do equipamento num lugar só.</p>{{end}}</div>{{end}}
{{template "pv-senha" .}}
{{if .Checks}}<div class="card pv-agora{{if .Blocked}} pv-atencao{{end}}" id="autorizar"><p class="pv-vez">{{if .CanAuthorize}}É a sua vez{{else}}É a vez de quem autoriza{{end}}</p><div class="pv-titulo"><h2>Autorizar a formatação</h2></div>
<ul class="pv-checks">{{range .Checks}}<li class="n-{{.Level}}">{{template "pv-nivel" .Level}}<span><b>{{.Label}}</b> {{.Text}}{{if .Href}} <a href="{{.Href}}">{{.Link}}</a>{{end}}</span></li>{{end}}</ul>
{{if .Blocked}}<p class="aviso erro">Este computador não pode ser formatado agora.</p>{{else if .CanAuthorize}}<form class="formulario separado" method="post" action="{{.Row.Href}}/autorizar"><input type="hidden" name="versao" value="{{.Version}}">
<div class="pv-campos"><div class="campo"><label for="pv-confirma">Para confirmar, escreva o {{.ConfirmLabel}} do computador</label><input type="text" id="pv-confirma" name="confirma" autocomplete="off" autocapitalize="characters" spellcheck="false" maxlength="120" required></div>
<div class="campo"><label for="pv-prazo">Vale por</label><select id="pv-prazo" name="prazo">{{range .Terms}}<option value="{{.}}">{{.}} dia{{if gt . 1}}s{{end}}</option>{{end}}</select></div></div>
{{if .Warned}}<p><label><input type="checkbox" name="ciente" value="sim" required> Li os avisos acima, e este computador pode ser formatado assim mesmo</label></p>{{end}}
<p class="acoes"><button class="perigo" type="submit">Autorizar a formatação</button></p></form>
<p class="muted">Autorizar não apaga nada: diz que o técnico pode formatar, até o prazo.</p>{{else}}<p class="muted">Quem autoriza é o administrador do painel.</p>{{end}}</div>{{end}}
{{if .Steps}}{{template "prov-roteiro" .}}{{end}}
</div><aside class="pv-lado" aria-label="Resumo da ficha"><div class="card"><h2>Resumo</h2>
<h3>{{if .Open}}O que ele vai ser{{else}}O destino{{end}}</h3><dl class="dados">{{range .Target}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl>
<h3>O computador</h3><dl class="dados">{{range .Facts}}<dt>{{.Label}}</dt><dd>{{if .Mono}}<code>{{.Value}}</code>{{else}}{{.Value}}{{end}}</dd>{{end}}</dl>
<h3>A imagem</h3><dl class="dados"><dt>Nome</dt><dd>{{.Row.ImageName}}</dd>{{if .Row.ImageRevision}}<dt>Revisão</dt><dd>{{.Row.ImageRevision}}, a que foi autorizada</dd>{{end}}{{with .Image}}{{with .Answer.Domain}}<dt>Domínio</dt><dd>{{.}}</dd>{{end}}{{if .Version}}<dt>Versão</dt><dd>{{.Version}}</dd>{{end}}{{if .Edition}}<dt>Edição</dt><dd>{{.Edition}}</dd>{{end}}{{if .Source}}<dt>Onde está</dt><dd>{{.Source}}</dd>{{end}}{{if .SHA256}}<dt>SHA-256</dt><dd><code>{{.SHA256}}</code></dd>{{end}}{{if .Notes}}<dt>Observações</dt><dd class="col-texto"><span class="help-texto">{{.Notes}}</span></dd>{{end}}{{end}}</dl></div>
<div class="card" id="historia"><h2>História</h2><ol class="pv-historia">{{range .Events}}<li><b>{{.What}}</b>{{if .Detail}}<span>{{.Detail}}</span>{{end}}<small class="muted">{{.When}} · {{.By}}</small></li>{{end}}</ol><p class="muted">Ficha nº {{.Row.ID}}, aberta por {{.Row.CreatedBy}}.</p></div>
{{if and .Support .Open}}<div class="card pv-outras"><h2>Se algo mudou</h2>
{{if .Waiting}}<details><summary>O computador já voltou, e a ficha não percebeu</summary><form class="formulario separado" method="post" action="{{.Row.Href}}/pronto"><p class="muted">O patchd o reconhece sozinho pela série ou pelo tombo no nome, assim que o agente se registra. Se isso não aconteceu, diga qual é.</p><div class="campo"><label for="pv-qual">Nome do computador no parque</label><input type="text" id="pv-qual" name="computador" maxlength="255" required spellcheck="false" value="{{.Row.Hostname}}"></div><p class="acoes"><button type="submit">É este</button></p></form></details>{{end}}
{{if .Authorized}}<details><summary>Desfazer a autorização</summary><form class="formulario separado" method="post" action="{{.Row.Href}}/desautorizar"><div class="campo"><label for="pv-volta">Por que</label><textarea id="pv-volta" name="nota" rows="2" minlength="{{.MinNote}}" maxlength="{{.MaxNote}}" required placeholder="Ex.: a pessoa ainda precisa do computador."></textarea></div><p class="acoes"><button type="submit">Desfazer</button></p></form></details>{{end}}
<details><summary>Cancelar a ficha</summary><form class="formulario separado" method="post" action="{{.Row.Href}}/cancelar"><div class="campo"><label for="pv-fim">Por que</label><textarea id="pv-fim" name="nota" rows="2" minlength="{{.MinNote}}" maxlength="{{.MaxNote}}" required placeholder="Ex.: não vai mais ser formatado."></textarea></div><p class="acoes"><button class="perigo" type="submit">Cancelar a ficha</button></p></form></details></div>{{end}}
</aside></div>
</div>{{template "fim"}}`))

	template.Must(pages.New("pv-formatar").Parse(`{{define "pv-boot"}}<li><b>Ligue o computador pelo pen drive.</b> O menu de inicialização abre com F12 na maioria deles; em outros, F9, F11 ou Esc.{{if .}} Se o Windows ainda liga, segure Shift e clique em Reiniciar, na tela de entrada. Ou, com o pen drive já ligado, <a href="{{.}}?aba=bios#boot">peça daqui</a> que ele inicie por ali uma vez, ou que pare na tela da BIOS.{{end}} Com o cabo de rede, a ficha acompanha sozinha: a instalação começou, o sistema está no disco, o computador voltou.</li>{{end}}
{{define "pv-formatar"}}{{with .BIOS}}<div class="aviso atencao pv-bios" id="bios"><p>{{.Text}}</p>{{if .CanOpen}}<form method="post" action="{{$.Row.Href}}/bios"><input type="hidden" name="acao" value="liberar"><button class="sec" type="submit">Liberar o pen drive na BIOS</button></form>{{else}}<p><a href="{{.Href}}">Ver a BIOS deste computador</a></p>{{end}}</div>{{end}}{{$pen := false}}{{with .Media}}{{if not .Problem}}{{$pen = true}}{{end}}{{end}}{{if $pen}}<form class="formulario pv-pen" id="pendrive" method="post" action="{{.Row.Href}}/pendrive"{{if .Media.Join}} enctype="multipart/form-data"{{end}}>{{end}}
<ol class="pv-passos"><li><b>Confira o equipamento.</b> {{if .Row.Tombo}}Tombo <code>{{.Row.Tombo}}</code>{{if .Row.Serial}} e série <code>{{.Row.Serial}}</code>{{end}}{{else}}Série <code>{{.Row.Serial}}</code>{{end}}, na plaqueta e na etiqueta. Se não for este, pare.</li>
{{if .Format}}<li><b>Guarde os arquivos.</b> O que só existe nele está na folha <a href="{{.Format}}">Antes de formatar</a>.</li>{{end}}
{{if not $pen}}<li><b>Instale {{.Row.ImageName}}</b>{{with .Image.Source}}, que está em {{.}}{{end}}.</li><li><b>Dê o nome <code>{{.Row.Hostname}}</code></b> ao computador e instale o agente do patchd.</li></ol>{{with .Media}}{{if .Problem}}<p class="aviso atencao" id="pendrive">Há um pen drive que faz isso sozinho. Não dá para gerar agora: {{.Problem}}.</p>{{end}}{{end}}
{{else}}{{with .Media}}<li><b>Baixe os arquivos da ficha.</b> Eles respondem às perguntas do instalador, dão o nome <code>{{$.Row.Hostname}}</code> e põem o agente.{{if .Serial}} Antes de tocar no disco, conferem se é mesmo o computador de série <code>{{.Serial}}</code>.{{end}}{{if not .Account}} A imagem não tem conta local: o instalador vai pedir para criar uma.{{end}}{{if .NoZone}} <span class="nivel-atencao">O fuso não vai junto: escolha um em Configuração › Parâmetros › Fuso horário, ou o Windows entra com a hora errada.</span>{{end}}
<div class="pv-passo-corpo"><fieldset class="escolhas"><legend>O disco</legend><label class="opcao"><input type="radio" name="disco" value="escolher" checked><span>O técnico escolhe na tela<small>{{if .Own}}A tela mostra os discos, e o escolhido é apagado inteiro.{{else}}O instalador mostra os discos e as partições.{{end}}</small></span></label>
{{if .CanWipe}}<label class="opcao"><input type="radio" name="disco" value="apagar"><span>Apagar o disco interno inteiro, sem perguntar<small>Só no computador desta ficha, e só se ele tiver um disco só: com mais de um, a instalação para e avisa.</small></span></label></fieldset>
<div class="campo so-apagar"><label for="pv-apaga">Para apagar sem perguntar, escreva o {{$.ConfirmLabel}} do computador</label><input type="text" id="pv-apaga" name="confirma" maxlength="120" autocomplete="off" autocapitalize="characters" spellcheck="false"></div>{{else}}</fieldset><p class="muted">Sem o número de série na ficha, o pen drive não tem como conferir o computador, e por isso não apaga o disco sem perguntar.</p>{{end}}
{{if .Join}}<details class="pv-mais" id="dominio"><summary>Já entrar no domínio {{.Domain}} (opcional)</summary><p class="muted">Num computador do domínio, com a conta de quem pode criar computadores nele, rode o comando e escolha aqui o arquivo que ele gravar. Vai no pacote, e o patchd não guarda cópia.</p><pre class="comando copiar">{{.Join}}</pre>
<div class="campo"><label for="pv-dominio">O arquivo {{.JoinFile}}</label><input type="file" id="pv-dominio" name="dominio" accept=".txt,.djoin"><small class="muted">Sem ele, pôr no domínio continua sendo um passo do técnico.</small></div></details>{{end}}
<p class="acoes"><button type="submit">Baixar os arquivos (.zip)</button></p><p class="muted">Guarde como uma senha: tem o token que registra este computador. Baixar de novo invalida o anterior.</p></div></li>
<li><b>Ponha no pen drive.</b> {{.Where}} O LEIA-ME explica passo a passo.{{with $.Image.Source}} A mídia de {{$.Row.ImageName}} está em <span class="pv-caminho">{{.}}</span>.{{end}}</li>{{end}}
{{template "pv-boot" .Machine}}</ol></form>{{end}}{{end}}`))

	template.Must(pages.New("imagens").Parse(`{{template "topo" .}}<div class="pv-area">
{{template "pv-abas" (abasProvisionamento "imagens")}}
<header class="pv-cab"><div class="maq-id"><h1>{{.Title}}</h1><p class="muted">Gerencie as mídias do Windows e do Linux. Os arquivos continuam no local de origem.</p></div>{{if and .Admin .Rows}}<div class="maq-acoes"><a class="btn pv-principal" href="/painel/imagens?nova=1">Cadastrar uma imagem</a></div>{{end}}</header>
{{if .Rows}}{{$admin := .Admin}}<ul class="im-cartoes">{{range .Rows}}<li class="card{{if not .Active}} im-parada{{end}}"><header>{{template "pv-sistema" (eq .OS "linux")}}<div><h2>{{if $admin}}<a href="{{.Href}}">{{.Name}}</a>{{else}}{{.Name}}{{end}}</h2><p class="muted">{{.KindText}}{{if .Answer.Own}}, com a imagem de vocês{{end}}</p></div>{{if not .Active}}<span class="nivel-pill">fora de uso</span>{{else if not .Proven}}<span class="nivel-pill atencao">experimental</span>{{end}}</header>
<dl class="dados">{{if or .Version .Edition}}<dt>Versão</dt><dd>{{.Version}}{{if and .Version .Edition}}, {{end}}{{.Edition}}</dd>{{end}}<dt>Onde está</dt><dd>{{if .Source}}{{.Source}}{{else}}<span class="muted">não informado</span>{{end}}</dd>{{with .Known}}<dt>Mídia</dt><dd>conferida: {{.}}</dd>{{end}}{{with .Answer.Domain}}<dt>Domínio</dt><dd>{{.}}</dd>{{end}}</dl>
<footer class="muted"><span>{{if .Proven}}provada: {{.Proven}} {{if eq .Proven 1}}computador entregue{{else}}computadores entregues{{end}} com esta revisão{{else}}nenhum computador entregue ainda com esta revisão{{end}}</span><span>{{if .Uses}}{{.Uses}} {{if eq .Uses 1}}ficha{{else}}fichas{{end}}{{else}}nenhuma ficha ainda{{end}}</span><span>revisão {{.Revision}}, alterada em {{.Changed}}, por {{.UpdatedBy}}</span>{{if $admin}}<a class="btn" href="{{.Href}}" aria-label="Editar {{.Name}}">Editar</a>{{end}}</footer></li>{{end}}</ul>
{{else if not .Form}}<p class="vazio"><strong>Nenhuma imagem cadastrada</strong>Quem cadastra é o administrador do painel.</p>{{end}}
{{with .Form}}<form class="formulario pv-ficha im-form" method="post" action="/painel/imagens">{{if .ID}}<input type="hidden" name="id" value="{{.ID}}">{{end}}
<section class="card"><h2>Identificação da imagem</h2>
<fieldset class="escolhas pv-imagens"><legend>Instalador</legend>{{$k := .Kind}}{{range .Kinds}}<label class="opcao"><input type="radio" name="instalador" value="{{.ID}}" required{{if eq .ID $k}} checked{{end}}>{{if .OS}}{{template "pv-sistema" (eq .OS "linux")}}{{else}}<span class="pv-so" aria-hidden="true">` + icDisco + `</span>{{end}}<span><b>{{.Label}}</b></span></label>
{{end}}</fieldset>
<div class="campo so-outra"><label for="im-sistema">Que sistema ela instala</label><select id="im-sistema" name="sistema"><option value="windows"{{if eq .OS "windows"}} selected{{end}}>Windows</option><option value="linux"{{if eq .OS "linux"}} selected{{end}}>Linux</option></select><small class="muted">Destas o patchd acompanha a ficha, e não gera pen drive.</small></div>
<div class="pv-campos dois"><div class="campo"><label for="im-nome">Nome</label><input type="text" id="im-nome" name="nome" minlength="3" maxlength="80" required value="{{.Name}}" placeholder="Windows 11 Pro 25H2, padrão da casa"><small class="muted">Como ela aparece na hora de escolher.</small></div>
<div class="campo so-pen"><label for="im-produto">Sistema</label><select id="im-produto" name="produto">{{$p := .Product}}<option value="">Escolha…</option>{{range .Products}}<option value="{{.ID}}"{{if eq .ID $p}} selected{{end}}>{{.Label}}</option>{{end}}</select><small class="muted">Precisa combinar com o instalador acima: cada um lê um arquivo de resposta diferente.</small></div>
<div class="campo"><label for="im-versao">Versão</label><input type="text" id="im-versao" name="versao" maxlength="60" value="{{.Version}}" placeholder="25H2"></div>
<div class="campo"><label for="im-edicao">Edição</label><input type="text" id="im-edicao" name="edicao" maxlength="60" value="{{.Edition}}" placeholder="Windows 11 Pro"{{if .Within}} list="im-dentro"{{end}}>{{with .Within}}<datalist id="im-dentro">{{range .}}<option value="{{.Name}}">{{end}}</datalist>{{end}}<small class="muted">No Windows, o nome da edição como aparece na lista do instalador. No Fedora e no RHEL, o grupo de programas; em branco, a área de trabalho (<code>workstation-product-environment</code>). No Ubuntu e no Debian, deixe em branco.</small></div>
<div class="campo"><label for="im-arquitetura">Arquitetura</label><select id="im-arquitetura" name="arquitetura"><option value="amd64"{{if eq .Arch "amd64"}} selected{{end}}>x86-64 (a comum)</option><option value="arm64"{{if eq .Arch "arm64"}} selected{{end}}>ARM64</option></select></div></div></section>
<section class="card"><h2>Local e verificação do arquivo</h2>
<div class="so-windows"><fieldset class="escolhas pv-imagens"><legend>Que imagem</legend><label class="opcao"><input type="radio" name="midia" value="microsoft"{{if not .Answer.Own}} checked{{end}}><span><b>A da Microsoft, como veio</b><small>A ISO, ou o pen drive da ferramenta deles.</small></span></label>
<label class="opcao"><input type="radio" name="midia" value="propria"{{if .Answer.Own}} checked{{end}}><span><b>A nossa, já personalizada (.wim)</b><small>Capturada de um computador com os programas de vocês.</small></span></label></fieldset>
<div class="so-propria"><div class="campo pv-nome"><label for="im-indice">Número da imagem dentro do .wim</label>{{$n := or .Answer.Index 1}}{{if .Within}}<select id="im-indice" name="indice">{{range .Within}}<option value="{{.Index}}"{{if eq .Index $n}} selected{{end}}>{{.Index}}: {{.Name}}</option>{{end}}</select>{{else}}<input type="text" id="im-indice" name="indice" inputmode="numeric" maxlength="2" value="{{$n}}">{{end}}<small class="muted">Com uma só imagem no arquivo, é 1. Para ver: <code>dism /Get-ImageInfo /ImageFile:install.wim</code></small></div>
<details class="pv-mais"><summary>Como fazer a imagem de vocês, para dar certo aqui</summary><ol class="pv-passos"><li><b>Prepare um computador de referência</b> com o Windows e os programas. <b>Não instale o agente do patchd</b> nem ponha no domínio: a ficha faz os dois em cada computador, com a identidade dele.</li><li><b>Trabalhe sem internet</b>, com os instaladores num pen drive, e com a criptografia do disco desligada. Conectado, o Windows atualiza a loja e o Edge por conta própria: a loja faz o sysprep recusar, e o Edge recém-atualizado faz a captura parar.</li><li><b>Devolva o ambiente de recuperação à imagem, generalize e desligue</b>, num Prompt de administrador:<pre class="comando copiar">reagentc /disable
C:\Windows\System32\Sysprep\sysprep.exe /generalize /oobe /shutdown</pre>O primeiro guarda o ambiente de recuperação dentro da imagem: sem ele, os computadores ficam sem o <i>Restaurar o PC</i>. Sem o segundo, todos saem com a mesma identidade.</li><li><b>Capture</b> ligando por um pen drive do Windows, com Shift+F10:<pre class="comando copiar">dism /Capture-Image /ImageFile:E:\install.wim /CaptureDir:C:\ /Name:"Padrao da casa" /CheckIntegrity</pre>Confira as letras antes: no instalador, elas mudam.</li></ol></details></div></div>
<div class="campo"><label for="im-origem">Onde está o arquivo</label><input type="text" id="im-origem" name="origem" maxlength="300" value="{{.Source}}" placeholder="\\servidor\imagens\win11.iso, ou pen drive da bancada"></div>
<div class="campo"><label for="im-sha">SHA-256 do arquivo (opcional)</label><input type="text" id="im-sha" name="sha256" maxlength="100" spellcheck="false" value="{{.SHA256}}"><small class="muted">Para o técnico conferir que o arquivo é o certo. No Windows: certutil -hashfile win11.iso SHA256.</small></div>
<div class="campo so-pen"><label for="im-diz">O que a mídia diz (opcional, e evita erro na bancada)</label><textarea id="im-diz" name="diz" rows="5" maxlength="20000" spellcheck="false" class="mono">{{.Media}}</textarea>{{with .Known}}<small class="im-lida">Lida: {{.}}.</small>{{end}}<small class="muted">Com ela, o patchd confere a edição, a versão e a arquitetura, e recusa o que não está na mídia. Cole aqui:</small>
<div class="so-windows"><pre class="comando copiar">dism /Get-ImageInfo /ImageFile:D:\sources\install.wim</pre><small class="muted">A saída inteira, num Prompt de administrador, com a ISO aberta em D:. Para conferir também a arquitetura, cole embaixo a do mesmo comando com <code>/Index:6</code>, o número da que vai ser instalada. Se o arquivo for <code>install.esd</code>, troque o nome.</small></div>
<small class="muted so-linux">O conteúdo de um arquivo pequeno de dentro da ISO: <code>.disk/info</code>, no Ubuntu e no Debian; <code>.treeinfo</code>, no Fedora, no RHEL, no Rocky e no Alma.</small></div></section>
<section class="card so-pen so-linux"><h2>De onde vêm os pacotes</h2><div class="campo"><label for="im-espelho">Espelho da casa (opcional)</label><input type="url" id="im-espelho" name="espelho" maxlength="300" spellcheck="false" autocomplete="off" value="{{.Answer.Mirror}}" placeholder="https://espelho.exemplo.local/debian"><small class="muted">Em branco, os da mídia e os da distribuição. No Ubuntu e no Debian, a pasta que tem <code>dists</code> e <code>pool</code>; no Fedora e no RHEL, a que tem o arquivo <code>.treeinfo</code>, e só por https. Se ele não responder, a instalação para antes de tocar no disco. A conferência das assinaturas nunca é desligada.</small></div></section>
<section class="card so-pen" id="im-pendrive"><h2>O que o pen drive responde ao instalador</h2><p class="muted">O que ficar em branco, o instalador pergunta na hora.</p>
<div class="pv-campos dois"><div class="campo"><label for="im-idioma">Idioma da mídia</label><select id="im-idioma" name="idioma">{{$i := .Answer.Language}}{{range .Languages}}<option value="{{.ID}}"{{if eq .ID $i}} selected{{end}}>{{.Label}}</option>{{end}}</select><small class="muted">O da ISO: no Windows, se for outro, o instalador para e pergunta.</small></div>
<div class="campo"><label for="im-teclado">Teclado</label><select id="im-teclado" name="teclado">{{$t := .Answer.Keyboard}}{{range .Keyboards}}<option value="{{.ID}}"{{if eq .ID $t}} selected{{end}}>{{.Label}}</option>{{end}}</select></div></div>
<div class="campo"><label for="im-conta">Conta local de administrador</label><input type="text" id="im-conta" name="conta" maxlength="20" spellcheck="false" autocomplete="off" value="{{.Answer.Account}}" placeholder="suporte"><small class="muted">Com ela, a instalação vai até a tela de entrada sem perguntar nada. A senha é sorteada a cada pen drive.</small></div>
<div class="so-windows"><p><label><input type="checkbox" name="kms" value="sim"{{if .Answer.KMS}} checked{{end}}> Ativação por volume (KMS ou Active Directory): usa a chave pública da edição, que a Microsoft divulga</label></p>
<div class="pv-campos dois"><div class="campo"><label for="im-dominio">Domínio (só no Windows, opcional)</label><input type="text" id="im-dominio" name="dominio" maxlength="253" spellcheck="false" autocomplete="off" value="{{.Answer.Domain}}" placeholder="exemplo.local"><small class="muted">Com ele, a ficha diz o comando que cria a conta do computador, e o pen drive já o põe no domínio. Nenhuma senha passa por aqui.</small></div>
<div class="campo"><label for="im-ou">Unidade organizacional (opcional)</label><input type="text" id="im-ou" name="ou" maxlength="300" spellcheck="false" autocomplete="off" value="{{.Answer.Unit}}" placeholder="OU=Computadores,DC=exemplo,DC=local"></div></div></div></section>
<section class="card"><h2>Para quem usa</h2><div class="campo"><label for="im-notas">Observações</label><textarea id="im-notas" name="notas" rows="3" maxlength="1000" placeholder="O que ela já traz, o que falta fazer depois. Não escreva senhas.">{{.Notes}}</textarea></div>
<p><label><input type="checkbox" name="em-uso" value="sim"{{if .Active}} checked{{end}}> Em uso: aparece para escolher na ficha</label></p></section>
<div class="pv-gravar"><button type="submit">Salvar</button> <a href="/painel/imagens">Voltar sem gravar</a></div></form>{{end}}
{{if .Versions}}<section class="card im-versoes" id="versoes"><h2>Revisões</h2><p class="muted">Gravar uma mudança no que se instala cria uma revisão. A ficha já autorizada continua com a revisão que foi autorizada.</p>
<ol>{{range .Versions}}<li><div><b>Revisão {{.Number}}</b>{{if .Now}} <span class="nivel-pill">a de agora</span>{{end}}<small class="muted">{{.When}}, por {{.By}}</small>{{if .Changes}}<ul>{{range .Changes}}<li>{{.}}</li>{{end}}</ul>{{end}}</div>{{if and $.Admin (not .Now)}}<form method="post" action="{{.Back}}"><input type="hidden" name="versao" value="{{.Number}}"><button type="submit" class="sec">Usar esta de novo<span class="sr">, a revisão {{.Number}}</span></button></form>{{end}}</li>{{end}}</ol></section>{{end}}
</div>{{template "fim"}}`))
}
