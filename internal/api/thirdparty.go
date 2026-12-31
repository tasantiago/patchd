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

	"github.com/tasantiago/patchd/internal/aftereffect"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Patch › Terceiros reúne as instalações detectadas na frota e as pendências
// dos instaladores guardados, mesmo antes da primeira instalação.

// Situações da avaliação (internal/thirdparty), como chegam no protocolo.
const (
	tpOutdated  = "DESATUALIZADO"
	tpBelowMin  = "ABAIXO DO MÍNIMO"
	tpEOL       = "FORA DE SUPORTE"
	tpBadVer    = "VERSÃO ILEGÍVEL"
	tpNoRef     = "SEM REFERÊNCIA"
	tpOSVendor  = "CATÁLOGO DO SO"
	tpCurrent   = "em dia"
	tpPerPage   = 25
	tpMaxShownV = 3 // versões instaladas mostradas na lista
)

// tpProblem: a situação pede ação (atualizar, remover ou acertar a referência).
func tpProblem(state string) bool {
	switch state {
	case tpOutdated, tpBelowMin, tpEOL, tpBadVer, tpNoRef:
		return true
	}
	return false
}

// tpClass: a cor do selo, reaproveitando as dos estados da frota.
func tpClass(state string) string {
	switch state {
	case tpEOL, tpBelowMin:
		return "faltando"
	case tpOutdated:
		return "reboot_pendente"
	case tpCurrent:
		return "em_dia"
	}
	return "desconhecido"
}

// tpRank: a ordem das situações na tela (o mais grave primeiro).
func tpRank(state string) int {
	switch state {
	case tpEOL:
		return 0
	case tpBelowMin:
		return 1
	case tpOutdated:
		return 2
	case tpBadVer, tpNoRef:
		return 3
	case tpOSVendor:
		return 4
	}
	return 5
}

// tpInstall: uma instalação do programa numa máquina.
type tpInstall struct {
	MachineID, Machine, Name, Installed, State, Scope string
}

// tpProgram: um programa na frota, com as instalações.
type tpProgram struct {
	AppID, Program, Reference, Origin string
	Installs                          []tpInstall
	Problems, EOL, Outdated           int
}

// aggregateThirdParty junta as instalações por programa. Ordem: com instalação fora de
// suporte primeiro, depois quem tem mais instalações com problema, depois o nome.
func aggregateThirdParty(list []protocol.MachineItems) []tpProgram {
	by := map[string]*tpProgram{}
	var order []string
	for _, m := range list {
		for _, t := range m.ThirdParty {
			p := by[t.AppID]
			if p == nil {
				p = &tpProgram{AppID: t.AppID, Program: t.Program}
				by[t.AppID] = p
				order = append(order, t.AppID)
			}
			if p.Reference == "" {
				p.Reference, p.Origin = t.Reference, t.Origin
			}
			p.Installs = append(p.Installs, tpInstall{MachineID: m.MachineID, Machine: m.Hostname, Name: t.Name,
				Installed: t.Installed, State: t.State, Scope: t.Scope})
			if tpProblem(t.State) {
				p.Problems++
			}
			switch t.State {
			case tpEOL:
				p.EOL++
			case tpOutdated, tpBelowMin:
				p.Outdated++
			}
		}
	}
	out := make([]tpProgram, 0, len(order))
	for _, k := range order {
		p := by[k]
		slices.SortFunc(p.Installs, func(a, b tpInstall) int {
			return cmp.Or(cmp.Compare(tpRank(a.State), tpRank(b.State)), cmp.Compare(strings.ToLower(a.Machine), strings.ToLower(b.Machine)),
				cmp.Compare(a.MachineID, b.MachineID), cmp.Compare(a.Name, b.Name))
		})
		out = append(out, *p)
	}
	slices.SortStableFunc(out, func(a, b tpProgram) int {
		return cmp.Or(cmp.Compare(b.EOL, a.EOL), cmp.Compare(b.Problems, a.Problems), cmp.Compare(strings.ToLower(a.Program), strings.ToLower(b.Program)))
	})
	return out
}

func tpProgramPath(appID string) string {
	return "/painel/patch/programa?" + url.Values{"app": {appID}}.Encode()
}

// --- Lista --------------------------------------------------------------------------

type tpRow struct {
	Program, Href, Reference, Origin, Versions string
	Installs, Problems, EOL, Outdated          int
	Installer, InstallerClass, InstallerNote   string
	Sel                                        string // admin e versão guardada aguardando: o valor do lote
	Download                                   string // a versão de referência, mais nova que a guardada: para baixar
}

type tpView struct {
	pageBase
	Unavailable string
	tpPendingCounts
	Programs, Outdated, EOL, Hosts int
	DownloadHref                   string
	PendingHref                    string
	All                            bool // também programas em dia e pendências sem instalações
	Rows                           []tpRow
	Shown, Prev, Next              string
	// Filtro e lote.
	Q, Inst                          string
	Insts, Pers                      []optView
	HasFilter, CanBatch, ByInstaller bool
	Found, FilterWaiting             int
	MaxBatch                         int
	Hidden                           []optView
	AllHref, ProblemsHref            string
	NoRef                            int // com problema, mas sem versão de referência: só em "todos"
	WaitingHref, ClearHref           string
}

func (a *api) thirdPartyTab(w http.ResponseWriter, r *http.Request) {
	q := parseTPQuery(r.URL.Query())
	// Esses filtros tratam do instalador, independentemente da situação da frota.
	v := tpView{pageBase: a.base(r, "Patch · Terceiros", "patch"), Q: q.Q, Inst: q.Inst, MaxBatch: maxApproveBatch}
	v.Sub = "terceiros"
	v.ByInstaller = q.Inst == tpInstPending || q.Inst == tpInstWaiting || q.Inst == tpInstDownload
	if v.ByInstaller {
		q.All = true
		v.Sub = tpInstPending
	}
	v.All = q.All
	v.Flash, v.Error = tpBatchFlash(r.URL.Query())
	v.Flash = a.andGoes(v.Flash, r.URL.Query())
	for _, o := range tpInstFilters {
		v.Insts = append(v.Insts, optView{Value: o.V, Label: o.L, Selected: o.V == q.Inst})
	}
	for _, n := range patchPerPageOptions {
		v.Pers = append(v.Pers, optView{Value: strconv.Itoa(n), Label: strconv.Itoa(n), Selected: n == q.Per})
	}
	v.HasFilter = q.Q != "" || q.Inst != ""
	link := func(change func(*tpQuery)) string {
		c := q
		c.Page = 1
		change(&c)
		return c.href()
	}
	v.AllHref = link(func(c *tpQuery) { c.All = true })
	v.ProblemsHref = link(func(c *tpQuery) {
		c.All = false
		if v.ByInstaller {
			c.Inst = ""
		}
	})
	v.PendingHref = link(func(c *tpQuery) { c.All, c.Inst, c.Q = true, tpInstPending, "" })
	v.WaitingHref = link(func(c *tpQuery) { c.All, c.Inst, c.Q = true, tpInstWaiting, "" })
	v.DownloadHref = link(func(c *tpQuery) { c.All, c.Inst, c.Q = true, tpInstDownload, "" })
	v.ClearHref = tpQuery{All: q.All, Per: q.Per}.href()
	if a.compliance == nil {
		v.Unavailable = "Os programas de terceiros exigem o PostgreSQL com o catálogo."
		a.render(w, r, http.StatusOK, "patch-terceiros", v)
		return
	}
	ctx, cancel := a.complianceCtx(r)
	defer cancel()
	list, err := a.complianceItems(ctx)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "avaliar os programas de terceiros", err)
		return
	}
	inst, err := a.tpInstallers(r.Context())
	if err != nil {
		a.internalError(w, r, "listar instaladores", err)
		return
	}
	hosts := map[string]bool{}
	progs := aggregateThirdParty(list)
	identified := make(map[string]bool, len(progs))
	for _, p := range progs {
		identified[p.AppID] = true
		if p.Problems > 0 {
			v.Programs++
			for _, in := range p.Installs {
				if tpProblem(in.State) {
					hosts[in.MachineID] = true
				}
			}
		}
		v.Outdated += p.Outdated
		v.EOL += p.EOL
	}
	v.tpPendingCounts = countPendingInstallers(inst)
	v.Badges.ThirdParty = v.Pending
	if q.All {
		// Só para consulta e aprovação individual. O lote continua restrito à
		// frota, tanto na tela quanto na conferência em tpBatchAction.
		for id, in := range inst {
			if in.pending() && !identified[id] {
				progs = append(progs, tpProgram{AppID: id, Program: in.Name, Reference: in.Reference, Origin: in.Origin})
			}
		}
	}
	v.Hosts = len(hosts)
	shown, noRef := filterTP(progs, inst, q)
	v.NoRef = noRef
	v.Found = len(shown)
	for _, p := range shown {
		if len(p.Installs) > 0 && tpInstallerOf(inst, p.AppID).State == tpInstWaiting {
			v.FilterWaiting++
		}
	}
	v.CanBatch = v.Admin && v.FilterWaiting > 0
	v.Hidden = q.hidden()

	page, pages := pageOf(strconv.Itoa(q.Page), len(shown), q.Per)
	from, to := (page-1)*q.Per, min(page*q.Per, len(shown))
	at := func(n int) string { c := q; c.Page = n; return c.href() }
	if len(shown) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(shown))
	}
	if page > 1 {
		v.Prev = at(page - 1)
	}
	if page < pages {
		v.Next = at(page + 1)
	}
	macRules := a.macRules()
	for _, p := range shown[from:to] {
		var vers []string
		for _, in := range p.Installs {
			if !slices.Contains(vers, in.Installed) {
				vers = append(vers, in.Installed)
			}
		}
		text := strings.Join(vers[:min(len(vers), tpMaxShownV)], ", ")
		if len(vers) > tpMaxShownV {
			text += fmt.Sprintf(" e mais %d", len(vers)-tpMaxShownV)
		}
		row := tpRow{Program: p.Program, Href: tpProgramPath(p.AppID), Reference: dash(p.Reference), Origin: p.Origin,
			Versions: dash(text), Installs: len(p.Installs), Problems: p.Problems, EOL: p.EOL, Outdated: p.Outdated}
		in := tpInstallerOf(inst, p.AppID)
		if in.Download {
			row.Download = in.Reference
		}
		switch in.State {
		case tpInstWaiting:
			row.Installer, row.InstallerClass = "aguardando "+in.Newest, "reboot_pendente"
			if in.Approved != "" {
				row.InstallerNote = "aprovada: " + in.Approved
			}
			if v.Admin && len(p.Installs) > 0 {
				row.Sel = tpSel(p.AppID, in.Newest)
			}
		case tpInstApproved:
			row.Installer, row.InstallerClass = "aprovado "+in.Approved, "em_dia"
		case tpInstNone:
			row.Installer, row.InstallerClass = "nada guardado", "sem_dado_recente"
		default:
			row.Installer, row.InstallerNote = "", "o patchd não instala"
			if macRules[p.AppID].ID != "" {
				row.InstallerNote = "nos Macs, em Computadores › Macs › Programas"
			}
		}
		v.Rows = append(v.Rows, row)
	}
	a.render(w, r, http.StatusOK, "patch-terceiros", v)
}

// complianceCtx: o prazo das avaliações da frota.
func (a *api) complianceCtx(r *http.Request) (context.Context, context.CancelFunc) {
	return context.WithTimeout(r.Context(), complianceTimeout)
}

// pageOf: a página pedida, entre 1 e a última.
func pageOf(raw string, n, per int) (page, pages int) {
	pages = max(1, (n+per-1)/per)
	page, _ = strconv.Atoi(raw)
	return min(max(page, 1), pages), pages
}

// --- Programa -----------------------------------------------------------------------

type tpInstallRow struct {
	tpInstall
	Label, Class, ScopeLabel string
}

type tpProgramView struct {
	pageBase
	P      tpProgram
	Rows   []tpInstallRow
	Custom bool   // incluído pelo painel (customapps.go)
	Effect string // o que começou depois de uma versão dele (aftereffect.go)
	// Instaladores guardados e aprovação (Aula 14.5); Install nil: a regra não tem install.
	Install  *tpInstallInfo
	Mac      *macProgram // nos Macs, pelo Installomator (tpmac.go); nil: sem regra, ou nenhum Mac o tem
	Versions []tpVersionRow
	MaxNote  int
	// Aula 23.3: baixar pelo painel e o andamento do download deste programa.
	CanFetch bool
	Kinds    []tpKindOption // Aula 23.5: os tipos além do da regra
	RuleType string
	// NoRuleType: a versão aprovada sem o instalador do tipo da regra (a instalação nova na
	// Central fica indisponível); "" quando não falta.
	NoRuleType string
	// Signer: a assinatura dos instaladores guardados contra a que o programa exige.
	Signer *tpSignerNote
	// Source: a fonte do instalador (o winget ou o site do fabricante); nil no instalador próprio.
	Source    *tpSourceView
	Fetch     *tpFetchStatus
	OtherBusy string // outro programa baixando agora (um download por vez)
	// Upload: o envio do instalador próprio (tpupload.go); nil: o programa vem do winget.
	Upload *tpUploadView
	// NewVersion: a versão de referência passou a guardada mais nova (nil: não passou).
	NewVersion  *tpInstaller
	Deliver     *deliverChoice // a pergunta ao aprovar (delivery.go)
	DeliverText string
}

func (a *api) thirdPartyProgramPage(w http.ResponseWriter, r *http.Request) {
	app := r.URL.Query().Get("app")
	v := tpProgramView{pageBase: a.base(r, "Programa", "patch")}
	v.Sub = "terceiros"
	v.Flash, v.Error = tpApprovalFlash(r.URL.Query())
	if what := r.URL.Query().Get("entrega"); what != "" {
		v.Flash = deliveryFlash(what, a.deliveryText())
	}
	v.Flash = a.andGoes(v.Flash, r.URL.Query())
	if app == "" || a.compliance == nil {
		a.render(w, r, http.StatusNotFound, "patch-nao-encontrado", v.pageBase)
		return
	}
	ctx, cancel := a.complianceCtx(r)
	defer cancel()
	list, err := a.complianceItems(ctx)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "avaliar os programas de terceiros", err)
		return
	}
	all := aggregateThirdParty(list)
	i := slices.IndexFunc(all, func(p tpProgram) bool { return p.AppID == app })
	switch {
	case i >= 0:
		v.P = all[i]
	case a.installRule(app) != nil:
		// Um programa com regra de instalação que nenhuma máquina tem ainda (o recém-incluído
		// pelo painel, ou o oferecido só para instalar): a página serve para baixar e aprovar.
		v.P = tpProgram{AppID: app, Program: a.installRule(app).Name}
		if v.P.Program == "" {
			v.P.Program = app
		}
	case a.macRules()[app].ID != "":
		v.P = tpProgram{AppID: app, Program: a.macRules()[app].Name}
	default:
		a.render(w, r, http.StatusNotFound, "patch-nao-encontrado", v.pageBase)
		return
	}
	macs, err := a.macPrograms(ctx)
	if err != nil {
		a.internalError(w, r, "ler os programas dos Macs", err)
		return
	}
	if i := slices.IndexFunc(macs, func(p macProgram) bool { return p.ID == app }); i >= 0 {
		v.Mac = &macs[i]
	}
	v.Custom = a.isCustom(app)
	v.Title = v.P.Program
	v.Effect = a.effectOn(r.Context(), func(s aftereffect.Suspect) bool {
		return s.Type == jobs.TypeThirdParty && strings.HasPrefix(s.Key, app+" ")
	})
	for _, in := range v.P.Installs {
		v.Rows = append(v.Rows, tpInstallRow{tpInstall: in, Label: strings.ToLower(in.State), Class: tpClass(in.State), ScopeLabel: scopeLabel(in.Scope)})
	}
	if err := a.fillInstallers(r, &v); err != nil {
		a.internalError(w, r, "listar os instaladores guardados", err)
		return
	}
	a.render(w, r, http.StatusOK, "patch-programa", v)
}

func scopeLabel(s string) string {
	if s == "user" {
		return "usuário"
	}
	return "máquina"
}

// --- Na máquina ---------------------------------------------------------------------

// tpMachineRow: um programa de terceiros na aba Pendências da máquina.
type tpMachineRow struct {
	protocol.ThirdPartyItem
	Label, Class, ScopeLabel, Href string
}

// thirdPartyRows: os programas com problema, o mais grave primeiro, e quantos estão em dia.
func thirdPartyRows(list []protocol.ThirdPartyItem) (rows []tpMachineRow, current int) {
	for _, t := range list {
		if !tpProblem(t.State) {
			if t.State == tpCurrent {
				current++
			}
			continue
		}
		rows = append(rows, tpMachineRow{ThirdPartyItem: t, Label: strings.ToLower(t.State), Class: tpClass(t.State),
			ScopeLabel: scopeLabel(t.Scope), Href: tpProgramPath(t.AppID)})
	}
	slices.SortStableFunc(rows, func(a, b tpMachineRow) int {
		return cmp.Or(cmp.Compare(tpRank(a.State), tpRank(b.State)), cmp.Compare(strings.ToLower(a.Program), strings.ToLower(b.Program)))
	})
	return rows, current
}
