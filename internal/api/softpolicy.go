package api

import (
	"bytes"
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

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/softpolicy"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Inventário › Não autorizados (docs/programas-nao-autorizados.md): a lista de programas que a
// instituição não quer é do admin; o inventário novo de cada máquina é comparado com ela, e o
// que aparece vira aviso (internal/alerts). Nada sai sozinho: remover é um pedido do admin, e a
// máquina que precisa do programa ganha uma exceção.

const (
	softPolicyHref = "/painel/inventario/nao-autorizados"
	softFleetEvery = time.Hour // a página refaz a comparação do parque no máximo a cada hora
	softPerPage    = 50
	softRecentDays = 7
	maxSoftAdd     = 40
)

// matchSoftware: os programas do inventário que as regras não autorizam.
func matchSoftware(rules []store.SoftwareRule, machineID, os string, list []protocol.Software) []store.SoftwareFinding {
	var out []store.SoftwareFinding
	seen := map[string]bool{}
	for _, r := range rules {
		for _, s := range list {
			k := fmt.Sprint(r.ID, "\x00", s.Name, "\x00", s.Source)
			if s.Name == "" || s.IsUpdate || s.Source == protocol.SourceMacReceipt || seen[k] || !matchesRule(r, os, s.Name, s.Title, s.Publisher) {
				continue // o recibo continua no Mac depois de o programa sair
			}
			seen[k] = true
			out = append(out, store.SoftwareFinding{MachineID: machineID, RuleID: r.ID, Software: s})
		}
	}
	return out
}

// matchesRule: a regra reconhece o programa pelo nome do inventário ou, no Linux, pelo do menu (o pacote do Steam se chama steam-launcher).
func matchesRule(r store.SoftwareRule, os, name, title, publisher string) bool {
	return r.Match(os, name, publisher) || title != "" && r.Match(os, title, publisher)
}

// checkSoftwarePolicy compara o inventário que acabou de chegar. Um erro aqui não recusa o
// inventário: o próximo que chegar, de qualquer máquina, refaz a comparação do parque (o agente só
// manda de novo o que mudou, e o programa ficaria sem aviso até alguém abrir a página).
func (a *api) checkSoftwarePolicy(ctx context.Context, id string, rep protocol.InventoryReport) {
	if a.softMissed.CompareAndSwap(true, false) {
		if err := a.checkSoftwareFleet(context.WithoutCancel(ctx), nil); err != nil {
			a.softMissed.Store(true)
			a.logger.Error("programas não autorizados: refazer a comparação do parque", "error", err, "request_id", RequestID(ctx))
		}
		return
	}
	rules, err := a.store.SoftwareRules(ctx)
	if err == nil && len(rules) == 0 {
		return
	}
	added, found, now := 0, matchSoftware(rules, id, rep.OS.Family, rep.Software), a.now()
	if err == nil {
		added, err = a.store.SaveSoftwareFindings(ctx, id, found, now)
	}
	if err != nil {
		a.softMissed.Store(true)
		a.logger.Error("programas não autorizados: conferir o inventário", "machine_id", id, "error", err, "request_id", RequestID(ctx))
		return
	}
	if added > 0 {
		a.logger.Warn("programa não autorizado na máquina", "machine_id", id, "novos", added)
		names := make([]string, 0, len(found))
		for _, f := range found {
			names = append(names, strings.TrimSpace(f.Software.Name+" "+f.Software.Version))
		}
		a.security(ctx, store.SecurityEvent{Action: siem.NotAllowed, MachineID: id, Target: rep.OS.Hostname, Detail: strings.Join(names, ", ")})
	}
}

// checkSoftwareFleet compara o parque inteiro. atRule: as regras que acabaram de entrar (o que
// elas acham já estava lá: não vira aviso).
func (a *api) checkSoftwareFleet(ctx context.Context, atRule map[int64]bool) error {
	rules, err := a.store.SoftwareRules(ctx)
	if err != nil {
		return err
	}
	start := a.now()
	var list []store.SoftwareFinding
	if len(rules) > 0 {
		rows, err := a.store.FleetSoftware(ctx)
		if err != nil {
			return err
		}
		type key struct{ os, pub string }
		names := map[key][]string{}
		for _, r := range rows {
			k := key{r.OSFamily, r.Publisher}
			if !slices.Contains(names[k], r.Name) && slices.ContainsFunc(rules, func(q store.SoftwareRule) bool {
				return matchesRule(q, r.OSFamily, r.Name, r.Title, r.Publisher)
			}) {
				names[k] = append(names[k], r.Name)
			}
		}
		for k, n := range names {
			ins, err := a.store.SoftwareInstalls(ctx, k.os, n, k.pub)
			if err != nil {
				return err
			}
			by := map[string][]protocol.Software{}
			for _, i := range ins {
				by[i.MachineID] = append(by[i.MachineID], protocol.Software{Name: i.Name, Title: i.Title, Version: i.Version, Publisher: k.pub, Scope: i.Scope, Uninstall: i.Uninstall,
					Source: i.Source, ProductCode: i.ProductCode, User: i.User})
			}
			for id, sw := range by {
				list = append(list, matchSoftware(rules, id, k.os, sw)...)
			}
		}
		for i := range list {
			list[i].AtRule = atRule[list[i].RuleID]
		}
	}
	if _, err := a.store.SaveSoftwareFindings(ctx, "", list, start); err != nil {
		return err
	}
	a.softFleetAt.Store(start.UnixNano())
	return nil
}

func findingEntry(f store.SoftwareFinding) store.SoftwareEntry {
	s := f.Software
	return store.SoftwareEntry{MachineID: f.MachineID, Hostname: f.Hostname, Name: s.Name, Publisher: s.Publisher, Version: s.Version, Scope: s.Scope,
		Uninstall: s.Uninstall, Source: s.Source, ProductCode: s.ProductCode, User: s.User}
}

type softRuleRow struct {
	ID                                    int64
	Name, Publisher, OS, Reason, By, Href string
	Machines, Allowed, Recent, Removable  int
}

type softFindingRow struct {
	ID                               string
	Machine, Name, Version, Scope    string
	Since, Value, Why, Rule, RuleOwn string
	RuleID                           int64
	Removable, Allowed, New          bool
}

type softPreviewRow struct {
	Name     string
	Found    string // os programas do inventário que ele pega
	Machines int
	Already  bool
}

type softPolicyView struct {
	pageBase
	Rules            []softRuleRow
	Machines, Recent int
	RecentDays       int
	Rows             []softFindingRow
	Total            int
	Shown            string
	Prev, Next       string
	Rule             *softRuleRow // só esta regra (?regra=)
	CanRemove        bool
	Presets          []softpolicy.Preset
	OSes             []struct{ ID, Label string }
	// a prévia do que entra na lista
	Preview                    []softPreviewRow
	Pub, OS, Reason, FormName  string
	PreviewError, Error, Notes string
	CSVHref                    string
}

// softPolicyPage: GET /painel/inventario/nao-autorizados (regra=, pagina=; a prévia: nome= ou
// grupo=, fabricante=, so=, motivo=).
func (a *api) softPolicyPage(w http.ResponseWriter, r *http.Request) {
	ctx, q := r.Context(), r.URL.Query()
	if a.now().Sub(time.Unix(0, a.softFleetAt.Load())) > softFleetEvery {
		if err := a.checkSoftwareFleet(context.WithoutCancel(ctx), nil); err != nil {
			a.internalError(w, r, "comparar o parque com a lista de não autorizados", err)
			return
		}
	}
	v := softPolicyView{pageBase: a.base(r, "Programas não autorizados", "inventario"), RecentDays: softRecentDays, Presets: softpolicy.Presets, OSes: programOS}
	rules, err := a.store.SoftwareRules(ctx)
	if err != nil {
		a.internalError(w, r, "ler a lista de não autorizados", err)
		return
	}
	found, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{})
	if err != nil {
		a.internalError(w, r, "ler os programas não autorizados", err)
		return
	}
	can := func(store.SoftwareEntry) (bool, string) { return false, "" }
	if v.Admin && a.jobKey != nil {
		if can, err = a.uninstallable(ctx); err != nil {
			a.internalError(w, r, "conferir o que pode sair", err)
			return
		}
	}
	one, _ := strconv.ParseInt(q.Get("regra"), 10, 64)
	v.CSVHref = softPolicyHref + ".csv"
	if one > 0 {
		v.CSVHref += "?regra=" + strconv.FormatInt(one, 10)
	}
	recent := a.now().AddDate(0, 0, -softRecentDays)
	byRule := map[int64]*softRuleRow{}
	ruleMachines := map[string]bool{}
	for _, x := range rules {
		row := softRuleRow{ID: x.ID, Name: x.Name, Publisher: x.Publisher, OS: anyOS(x.OS), Reason: x.Reason, By: x.CreatedBy,
			Href: fmt.Sprintf("%s?regra=%d", softPolicyHref, x.ID)}
		byRule[x.ID] = &row
	}
	machines, news := map[string]bool{}, map[string]bool{}
	var rows []softFindingRow
	for _, f := range found {
		rr := byRule[f.RuleID]
		if rr == nil {
			continue
		}
		isNew := !f.AtRule && f.FirstSeen.After(recent)
		row := softFindingRow{ID: f.MachineID, Machine: cmp.Or(f.Hostname, short(f.MachineID)), Name: f.Software.Name, Version: dash(f.Software.Version),
			Scope: softScope(f.Software.Scope), Since: a.stamp(f.FirstSeen), Rule: rr.Name, RuleOwn: rr.Href, RuleID: f.RuleID, Allowed: f.Allowed, New: isNew && !f.Allowed,
			Value: f.MachineID + "|" + strconv.FormatInt(f.ID, 10)}
		k := softRuleKey(f)
		if f.Allowed {
			if !ruleMachines[k] {
				rr.Allowed++
			}
		} else {
			if row.Removable, row.Why = can(findingEntry(f)); row.Removable {
				rr.Removable++
			}
			if !ruleMachines[k] {
				rr.Machines++
				if isNew {
					rr.Recent++
				}
			}
			machines[f.MachineID] = true
			if isNew {
				news[f.MachineID] = true
			}
		}
		ruleMachines[k] = true
		if one == 0 && !f.Allowed || one == f.RuleID {
			rows = append(rows, row)
		}
	}
	for _, x := range rules {
		v.Rules = append(v.Rules, *byRule[x.ID])
	}
	if one > 0 {
		if v.Rule = byRule[one]; v.Rule == nil {
			http.Redirect(w, r, softPolicyHref, http.StatusSeeOther)
			return
		}
		v.CanRemove = v.Admin && v.Rule.Removable > 0
	}
	v.Machines, v.Recent, v.Total = len(machines), len(news), len(rows)
	page, pages := pageOf(q.Get("pagina"), len(rows), softPerPage)
	from, to := (page-1)*softPerPage, min(page*softPerPage, len(rows))
	v.Rows = rows[from:to]
	link := func(p int) string {
		u := url.Values{"pagina": {strconv.Itoa(p)}}
		if one > 0 {
			u.Set("regra", strconv.FormatInt(one, 10))
		}
		return softPolicyHref + "?" + u.Encode() + "#encontrados"
	}
	if len(rows) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(rows))
	}
	if page > 1 {
		v.Prev = link(page - 1)
	}
	if page < pages {
		v.Next = link(page + 1)
	}
	if v.Admin && one == 0 {
		if err := a.softPreview(ctx, &v, q, rules); err != nil {
			a.internalError(w, r, "montar a prévia", err)
			return
		}
	}
	if q.Get("erro") != "" {
		v.Error = "Nada foi feito: " + shortError(q.Get("erro"), 200)
	}
	switch n, _ := strconv.Atoi(q.Get("n")); q.Get("feito") {
	case "incluir":
		v.Notes = fmt.Sprintf("%d programa(s) na lista. O que já estava instalado aparece abaixo; daqui em diante, o que aparecer vira aviso.", n)
	case "tirar":
		v.Notes = "Programa tirado da lista."
	case "autorizar":
		v.Notes = "Exceção gravada."
	case "remover":
		v.Notes = fmt.Sprintf("%d remoção(ões) pedida(s): acompanhe em Execuções. O programa some daqui no próximo inventário da máquina.", n)
	}
	a.render(w, r, http.StatusOK, "nao-autorizados", v)
}

func softRuleKey(f store.SoftwareFinding) string { return fmt.Sprint(f.RuleID, "|", f.MachineID) }

func anyOS(id string) string {
	if id == "" {
		return "qualquer sistema"
	}
	return programOSLabel(id)
}

func softScope(s string) string {
	if s == "user" {
		return "só um usuário"
	}
	return "a máquina toda"
}

// softPreview: o que cada nome pegaria hoje, antes de entrar na lista.
func (a *api) softPreview(ctx context.Context, v *softPolicyView, q url.Values, rules []store.SoftwareRule) error {
	names := q["nome"]
	v.Pub, v.OS, v.Reason = texto.Clip(strings.TrimSpace(q.Get("fabricante")), 200), q.Get("so"), texto.Clip(strings.TrimSpace(q.Get("motivo")), 400)
	if p, ok := softpolicy.PresetByID(q.Get("grupo")); ok {
		names, v.Reason, v.Pub, v.OS = p.Names, p.Reason, "", ""
	} else if len(names) > 0 {
		v.FormName = texto.Clip(names[0], 200)
	}
	if len(names) == 0 {
		return nil
	}
	list, _, _, err := a.fleetPrograms(ctx)
	if err != nil {
		return err
	}
	for _, n := range names[:min(len(names), maxSoftAdd)] {
		rule, err := softpolicy.Rule{Name: n, Publisher: v.Pub, OS: v.OS, Reason: v.Reason}.Clean()
		if err != nil {
			v.PreviewError, v.Preview = err.Error(), nil
			return nil
		}
		row := softPreviewRow{Name: rule.Name, Already: slices.ContainsFunc(rules, func(o store.SoftwareRule) bool {
			return strings.EqualFold(o.Name, rule.Name) && strings.EqualFold(o.Publisher, rule.Publisher) && o.OS == rule.OS
		})}
		var hits []string
		for _, p := range list {
			if slices.ContainsFunc(p.Names, func(n string) bool { return rule.Match(p.OS, n, p.Publisher) }) {
				row.Machines += p.Installs
				hits = append(hits, p.Name)
			}
		}
		slices.Sort(hits)
		hits = slices.Compact(hits)
		if row.Found = strings.Join(hits[:min(len(hits), 5)], ", "); len(hits) > 5 {
			row.Found += fmt.Sprintf(" e mais %d", len(hits)-5)
		}
		v.Preview = append(v.Preview, row)
	}
	return nil
}

func (a *api) softBack(w http.ResponseWriter, r *http.Request, rule int64, kv ...string) {
	u := url.Values{}
	if rule > 0 {
		u.Set("regra", strconv.FormatInt(rule, 10))
	}
	for i := 0; i+1 < len(kv); i += 2 {
		u.Set(kv[i], kv[i+1])
	}
	http.Redirect(w, r, softPolicyHref+"?"+u.Encode(), http.StatusSeeOther)
}

func softForm(w http.ResponseWriter, r *http.Request) (id int64, ok bool) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return 0, false
	}
	if v := r.PathValue("id"); v != "" {
		var err error
		if id, err = strconv.ParseInt(v, 10, 64); err != nil || id <= 0 {
			http.NotFound(w, r)
			return 0, false
		}
	}
	return id, true
}

// softPolicyAddAction: POST .../incluir (nome=, repetido; fabricante, so, motivo).
func (a *api) softPolicyAddAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if _, ok := softForm(w, r); !ok {
		return
	}
	names := r.PostForm["nome"]
	if len(names) == 0 || len(names) > maxSoftAdd {
		a.softBack(w, r, 0, "erro", "marque de 1 a 40 programas")
		return
	}
	var clean []softpolicy.Rule
	for _, n := range names { // todos conferidos antes de gravar o primeiro
		c, err := softpolicy.Rule{Name: n, Publisher: r.PostFormValue("fabricante"), OS: r.PostFormValue("so"), Reason: r.PostFormValue("motivo")}.Clean()
		if err != nil {
			a.softBack(w, r, 0, "erro", err.Error())
			return
		}
		clean = append(clean, c)
	}
	fresh := map[int64]bool{}
	for _, c := range clean {
		id, err := a.store.AddSoftwareRule(r.Context(), store.SoftwareRule{Rule: c, CreatedBy: s.Username, CreatedAt: a.now()})
		if errors.Is(err, store.ErrRuleExists) {
			continue
		}
		if err != nil {
			a.internalError(w, r, "pôr na lista de não autorizados", err)
			return
		}
		fresh[id] = true
		a.audit(r, s, "programa.regra_incluir", c.Name, softRuleText(c))
	}
	if len(fresh) == 0 {
		a.softBack(w, r, 0, "erro", "a lista já tem estes programas")
		return
	}
	if err := a.checkSoftwareFleet(context.WithoutCancel(r.Context()), fresh); err != nil {
		a.softFleetAt.Store(0) // a página tenta de novo
		a.logger.Error("programas não autorizados: comparar o parque", "error", err, "request_id", RequestID(r.Context()))
	}
	a.softBack(w, r, 0, "feito", "incluir", "n", strconv.Itoa(len(fresh)))
}

func softRuleText(c softpolicy.Rule) string {
	return fmt.Sprintf("%s · fabricante: %s · %s · %s", c.Name, cmp.Or(c.Publisher, "qualquer"), anyOS(c.OS), cmp.Or(c.Reason, "sem motivo"))
}

// softPolicyDeleteAction: POST .../{id}/tirar.
func (a *api) softPolicyDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := softForm(w, r)
	if !ok {
		return
	}
	rule, found, err := a.store.DeleteSoftwareRule(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "tirar da lista de não autorizados", err)
		return
	}
	if !found {
		a.softBack(w, r, 0, "erro", "o programa não está mais na lista")
		return
	}
	a.audit(r, s, "programa.regra_tirar", rule.Name, softRuleText(rule.Rule))
	a.softBack(w, r, 0, "feito", "tirar")
}

// softPolicyAllowAction: POST .../{id}/autorizar (maquina, valor=sim|nao).
func (a *api) softPolicyAllowAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := softForm(w, r)
	if !ok {
		return
	}
	machine, allow := r.PostFormValue("maquina"), r.PostFormValue("valor") == "sim"
	if !machineIDPattern.MatchString(machine) {
		http.Error(w, "máquina inválida", http.StatusBadRequest)
		return
	}
	done, err := a.store.SetSoftwareException(r.Context(), id, machine, allow, s.Username, a.now())
	if err != nil {
		a.internalError(w, r, "gravar a exceção", err)
		return
	}
	if !done {
		a.softBack(w, r, id, "erro", "a regra ou a máquina não existe mais")
		return
	}
	a.audit(r, s, "programa.excecao", machine, fmt.Sprintf("regra %d · autorizado: %s", id, yesNo(allow)))
	a.softBack(w, r, id, "feito", "autorizar")
}

// softPolicyRemoveAction: POST .../{id}/remover. modo=marcadas leva as marcadas (e=); modo=todas,
// todas as removíveis da regra, se a contagem (n) for a que o admin viu.
func (a *api) softPolicyRemoveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	id, ok := softForm(w, r)
	if !ok {
		return
	}
	fail := func(why string) { a.softBack(w, r, id, "erro", why) }
	if a.jobKey == nil {
		fail("o servidor está sem a chave de jobs")
		return
	}
	found, err := a.store.SoftwareFindings(r.Context(), store.SoftwareFindingFilter{RuleID: id})
	if err != nil {
		a.internalError(w, r, "ler os programas não autorizados", err)
		return
	}
	can, err := a.uninstallable(r.Context())
	if err != nil {
		a.internalError(w, r, "conferir o que pode sair", err)
		return
	}
	all := r.PostFormValue("modo") == "todas"
	var chosen []store.SoftwareEntry
	for _, f := range found {
		if f.Allowed || !all && !slices.Contains(r.PostForm["e"], f.MachineID+"|"+strconv.FormatInt(f.ID, 10)) {
			continue
		}
		if e := findingEntry(f); len(chosen) <= maxDupRemove {
			if ok, _ := can(e); ok {
				chosen = append(chosen, e)
			}
		}
	}
	switch n, err := strconv.Atoi(r.PostFormValue("n")); {
	case all && (err != nil || n != len(chosen)):
		fail(fmt.Sprintf("a lista mudou desde a página (agora são %d removíveis): confira e peça de novo", len(chosen)))
		return
	case len(chosen) == 0:
		fail("nenhum programa marcado pode sair agora")
		return
	case len(chosen) > maxDupRemove:
		fail(fmt.Sprintf("um pedido leva até %d remoções: marque por página", maxDupRemove))
		return
	}
	created, skipped, err := a.issueUninstalls(r, s, chosen, "não autorizado")
	if err != nil {
		a.internalError(w, r, "criar os jobs de remoção", err)
		return
	}
	a.audit(r, s, "programa.remover_nao_autorizado", chosen[0].Name, fmt.Sprintf("regra %d: %d remoção(ões) pedida(s), %d de fora", id, created, skipped))
	a.softBack(w, r, id, "feito", "remover", "n", strconv.Itoa(created))
}

// softPolicyCSV: GET /painel/inventario/nao-autorizados.csv?regra=.
func (a *api) softPolicyCSV(w http.ResponseWriter, r *http.Request) {
	id, _ := strconv.ParseInt(r.URL.Query().Get("regra"), 10, 64)
	rules, err := a.store.SoftwareRules(r.Context())
	var found []store.SoftwareFinding
	if err == nil {
		found, err = a.store.SoftwareFindings(r.Context(), store.SoftwareFindingFilter{RuleID: max(id, 0)})
	}
	if err != nil {
		a.internalError(w, r, "ler os programas não autorizados", err)
		return
	}
	names := map[int64]store.SoftwareRule{}
	for _, x := range rules {
		names[x.ID] = x
	}
	data := make([][]string, 0, len(found))
	for _, f := range found {
		s := f.Software
		data = append(data, []string{f.MachineID, f.Hostname, s.Name, s.Version, s.Publisher, softScope(s.Scope), names[f.RuleID].Name, names[f.RuleID].Reason,
			yesNo(f.Allowed), export.When(f.FirstSeen)})
	}
	a.sendCSV(w, r, "patchd-nao-autorizados-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error {
		return export.Table(b, []string{"id", "computador", "programa", "versao", "fabricante", "instalado_para", "regra", "motivo", "excecao", "visto_desde_utc"}, data)
	})
}

// machineForbidden: o que a máquina tem e a lista não autoriza, para a aba Software e o robô.
func (a *api) machineForbidden(ctx context.Context, id string) ([]softFindingRow, error) {
	found, err := a.store.SoftwareFindings(ctx, store.SoftwareFindingFilter{MachineID: id})
	if err != nil || len(found) == 0 {
		return nil, err
	}
	rules, err := a.store.SoftwareRules(ctx)
	if err != nil {
		return nil, err
	}
	var out []softFindingRow
	for _, f := range found {
		i := slices.IndexFunc(rules, func(r store.SoftwareRule) bool { return r.ID == f.RuleID })
		if i < 0 {
			continue
		}
		out = append(out, softFindingRow{ID: id, Name: f.Software.Name, Version: dash(f.Software.Version), Scope: softScope(f.Software.Scope), Since: a.stamp(f.FirstSeen),
			Rule: rules[i].Name, Why: rules[i].Reason, RuleID: f.RuleID, RuleOwn: fmt.Sprintf("%s?regra=%d", softPolicyHref, f.RuleID), Allowed: f.Allowed})
	}
	return out, nil
}

var _ = template.Must(pages.New("nao-autorizados").Parse(`{{template "topo" .}}
<h1>Inventário <span class="muted">› Não autorizados</span></h1>
{{template "inventario-abas" "nao-autorizados"}}
{{if .Error}}<p class="aviso erro" role="alert">{{.Error}}</p>{{end}}{{if .Notes}}<p class="aviso ok" role="status">{{.Notes}}</p>{{end}}
{{if .Rule}}{{with .Rule}}<p><a href="/painel/inventario/nao-autorizados">← Toda a lista</a></p>
<div class="card"><div class="card-cab"><h2>{{.Name}}</h2><span class="muted">posto na lista por {{.By}}</span></div>
<dl class="dados"><dt>Fabricante</dt><dd>{{if .Publisher}}{{.Publisher}}{{else}}qualquer{{end}}</dd><dt>Sistema</dt><dd>{{.OS}}</dd><dt>Motivo</dt><dd>{{if .Reason}}{{.Reason}}{{else}}—{{end}}</dd><dt>Computadores</dt><dd>{{.Machines}} com ele{{if .Allowed}} · {{.Allowed}} com exceção{{end}}</dd></dl>
{{if $.Admin}}<div class="acoes">{{if .Removable}}<form method="post" action="/painel/inventario/nao-autorizados/{{.ID}}/remover"><input type="hidden" name="modo" value="todas"><input type="hidden" name="n" value="{{.Removable}}"><button class="perigo" type="submit">Remover de todos os que podem sair agora ({{.Removable}})</button></form>{{end}}
<details class="excluir"><summary>Tirar da lista</summary><form method="post" action="/painel/inventario/nao-autorizados/{{.ID}}/tirar"><button class="sec" type="submit">Confirmar: tirar {{.Name}} da lista</button> <span class="muted">as exceções dele também saem; nada muda nos computadores</span></form></details></div>{{end}}</div>{{end}}
{{else}}{{if .Rules}}<ul class="kpis"><li><span class="kpi"><span class="kpi-rot">Computadores com programa não autorizado</span><span class="kpi-val{{if .Machines}} nivel-atencao{{end}}">{{.Machines}}</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Apareceram nos últimos {{.RecentDays}} dias</span><span class="kpi-val{{if .Recent}} nivel-erro{{end}}">{{.Recent}}</span></span></li>
<li><span class="kpi"><span class="kpi-rot">Programas na lista</span><span class="kpi-val">{{len .Rules}}</span></span></li></ul>{{end}}{{end}}

{{if .Preview}}<div class="card" id="previa"><div class="card-cab"><h2>Conferir antes de pôr na lista</h2><span class="muted">o que cada nome pega hoje no inventário</span></div>
<form method="post" action="/painel/inventario/nao-autorizados/incluir"><input type="hidden" name="fabricante" value="{{.Pub}}"><input type="hidden" name="so" value="{{.OS}}"><input type="hidden" name="motivo" value="{{.Reason}}">
<div class="tabela"><table><thead><tr><th>Incluir</th><th>Programa</th><th>Pega hoje</th><th>Instalações</th></tr></thead><tbody>
{{range .Preview}}<tr><td>{{if .Already}}<span class="muted">já está</span>{{else}}<input type="checkbox" name="nome" value="{{.Name}}" checked aria-label="incluir {{.Name}}">{{end}}</td><td><b>{{.Name}}</b></td><td>{{if .Found}}{{.Found}}{{else}}<span class="muted">nenhum</span>{{end}}</td><td class="num">{{.Machines}}</td></tr>{{end}}</tbody></table></div>
{{if .Reason}}<p class="muted">Motivo: {{.Reason}}</p>{{end}}
<p class="acoes"><button type="submit">Pôr na lista</button> <a class="btn sec" href="/painel/inventario/nao-autorizados">Desistir</a> <span class="muted">nada é removido; os computadores que já têm aparecem na lista, sem aviso no canal</span></p></form></div>{{end}}

<div class="card" id="encontrados"><div class="card-cab"><h2>{{if .Rule}}Computadores com {{.Rule.Name}}{{else}}Encontrados{{end}}</h2><span class="muted">{{.Shown}}{{if .Rows}} · <a href="{{.CSVHref}}">CSV</a>{{end}}</span></div>
{{if .Rows}}{{if .CanRemove}}<form id="soft-marcadas" method="post" action="/painel/inventario/nao-autorizados/{{.Rule.ID}}/remover"><input type="hidden" name="modo" value="marcadas"></form>{{end}}
<div class="tabela"><table><thead><tr><th>Computador</th><th>Programa</th><th>Instalado para</th><th>Visto desde</th>{{if .Admin}}<th>O que fazer</th>{{end}}</tr></thead><tbody>
{{range .Rows}}<tr><td class="nowrap">{{if and $.CanRemove .Removable}}<label class="check"><input type="checkbox" name="e" value="{{.Value}}" form="soft-marcadas"> {{end}}<a href="/painel/maquinas/{{.ID}}?aba=software">{{.Machine}}</a>{{if and $.CanRemove .Removable}}</label>{{end}}</td>
<td>{{.Name}} <code>{{.Version}}</code>{{if .New}} <span class="nivel-pill grave">novo</span>{{end}}{{if not $.Rule}}<br><small class="muted">regra: <a href="{{.RuleOwn}}">{{.Rule}}</a></small>{{end}}</td><td>{{.Scope}}</td><td class="nowrap">{{.Since}}</td>
{{if $.Admin}}<td>{{if .Allowed}}<span class="nivel-pill ok">exceção</span>{{else if .Removable}}<span class="muted">pode sair pelo patchd</span>{{else}}<small class="muted">{{.Why}}</small>{{end}}
{{if $.Rule}}<form method="post" action="/painel/inventario/nao-autorizados/{{.RuleID}}/autorizar"><input type="hidden" name="maquina" value="{{.ID}}"><input type="hidden" name="valor" value="{{if .Allowed}}nao{{else}}sim{{end}}"><button class="sec" type="submit">{{if .Allowed}}Tirar a exceção{{else}}Autorizar neste computador{{end}}</button></form>{{else}}<br><a href="{{.RuleOwn}}">remover ou autorizar</a>{{end}}</td>{{end}}</tr>{{end}}</tbody></table></div>
<nav class="paginas" aria-label="páginas">{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>
{{if .CanRemove}}<p class="acoes"><button class="perigo" type="submit" form="soft-marcadas">Remover os marcados</button> <span class="muted">pelo desinstalador do próprio programa, em silêncio</span></p>{{end}}
{{else if .Rules}}<p class="vazio"><strong>Nenhum computador tem programa da lista</strong>Quando um aparecer, o aviso chega no canal.</p>
{{else}}<p class="vazio"><strong>A lista está vazia</strong>{{if .Admin}}Comece por um dos grupos abaixo, ou digite um programa.{{else}}Um administrador escolhe os programas.{{end}}</p>{{end}}</div>

{{if not .Rule}}{{if .Admin}}<div class="card" id="incluir"><div class="card-cab"><h2>Pôr um programa na lista</h2><span class="muted">você confere o que ele pega antes de gravar</span></div>
{{if .PreviewError}}<p class="aviso erro" role="alert">{{.PreviewError}}</p>{{end}}
<p>Sugestões: {{range .Presets}}<a class="btn sec" href="/painel/inventario/nao-autorizados?grupo={{.ID}}#previa">{{.Label}}</a> {{end}}</p>
<form class="formulario" method="get" action="/painel/inventario/nao-autorizados#previa">
<div class="campo"><label for="na-nome">Programa</label><input id="na-nome" name="nome" value="{{.FormName}}" maxlength="120" required><small class="muted">a palavra inteira em qualquer parte do nome; com *, o nome todo: *VNC*</small></div>
<div class="campo"><label for="na-fab">Fabricante</label><input id="na-fab" name="fabricante" value="{{.Pub}}" maxlength="120"><small class="muted">vazio: qualquer um</small></div>
<div class="campo"><label for="na-so">Sistema</label><select id="na-so" name="so"><option value="">qualquer um</option>{{range .OSes}}<option value="{{.ID}}"{{if eq .ID $.OS}} selected{{end}}>{{.Label}}</option>{{end}}</select></div>
<div class="campo"><label for="na-mot">Motivo</label><input id="na-mot" name="motivo" value="{{if .FormName}}{{.Reason}}{{end}}" maxlength="300"><small class="muted">quem atende lê isto</small></div>
<p class="acoes"><button type="submit">Conferir</button></p></form></div>{{end}}
{{if .Rules}}<div class="card"><div class="card-cab"><h2>A lista</h2></div><div class="tabela"><table><thead><tr><th>Programa</th><th>Fabricante</th><th>Sistema</th><th>Motivo</th><th>Computadores</th><th>Exceções</th></tr></thead><tbody>
{{range .Rules}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{if .Publisher}}{{.Publisher}}{{else}}qualquer{{end}}</td><td>{{.OS}}</td><td>{{.Reason}}</td><td class="num">{{.Machines}}</td><td class="num">{{.Allowed}}</td></tr>{{end}}</tbody></table></div></div>{{end}}{{end}}
{{template "fim"}}`))
