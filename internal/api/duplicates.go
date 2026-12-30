package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Inventário › Programas duplicados: o mesmo programa instalado mais de uma vez na mesma
// máquina (duas versões do Java, o Zoom pelo MSI e pelo instalador, um runtime antigo que
// ficou). "O mesmo programa" é o mesmo nome sem a versão (o de Programas instalados), o mesmo
// fabricante e a mesma arquitetura: o x64 e o x86 de um runtime não são duplicados.
//
// Em cada máquina fica a instalação para a máquina toda de versão mais nova; as outras
// instalações para a máquina toda são as que podem sair, pelo job desinstalar de sempre
// (softwareremove.go), só com desinstalação silenciosa registrada e agente que remove. As por
// usuário aparecem, mas não saem (o agente roda como SYSTEM). Nada sai sem o admin pedir: pelas
// marcadas, ou por todas as do programa com a contagem que ele viu.

// dupTTL: passado isto, a próxima visita manda fazer outra lista.
const dupTTL = 10 * time.Minute

// dupsPerPage: programas (e máquinas, na página do programa) por página.
const dupsPerPage = 50

// maxDupRemove: jobs de remoção por pedido.
const maxDupRemove = 2000

// dupEntry: uma entrada a remover (ou não), com o motivo.
type dupEntry struct {
	store.SoftwareEntry
	Removable bool
	Why       string // por que não sai pelo patchd
}

// dupMachine: o programa duplicado numa máquina: o que fica e o que pode sair.
type dupMachine struct {
	MachineID, Hostname string
	Keep                *store.SoftwareEntry // nil: só instalações por usuário
	Others              []dupEntry
}

// dupProgram: um programa duplicado no parque.
type dupProgram struct {
	OS, Key, Name, Publisher, Arch string // Arch: a arquitetura (do registro e do nome), "" sem
	Machines                       []dupMachine
	Extra, Removable               int            // entradas a mais; quantas o patchd remove agora
	Combos                         map[string]int // "8.0.1 + 6.0.25" → máquinas
}

func (p dupProgram) href() string {
	return "/painel/inventario/duplicado?" + url.Values{"so": {p.OS}, "nome": {p.Key}, "fab": {p.Publisher}, "arq": {p.Arch}}.Encode()
}

// dupLists: o que a triagem do banco achou em cada sistema. A regra de cada entrada (se o patchd a remove, se a remoção já foi pedida) é de agora, e não da lista.
type dupLists struct {
	mu   sync.Mutex
	byOS map[string]*keptRead[[]store.SoftwareEntry]
}

func (d *dupLists) of(osID string) *keptRead[[]store.SoftwareEntry] {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.byOS == nil {
		d.byOS = map[string]*keptRead[[]store.SoftwareEntry]{}
	}
	if d.byOS[osID] == nil {
		d.byOS[osID] = &keptRead[[]store.SoftwareEntry]{}
	}
	return d.byOS[osID]
}

// archTag: a arquitetura escrita no nome ("(x64)", "(32-bit)"), normalizada.
func archTag(name string) string {
	t := strings.ToLower(progArch.FindString(name))
	switch {
	case t == "":
		return ""
	case strings.Contains(t, "arm64"):
		return "arm64"
	case strings.Contains(t, "x64"), strings.Contains(t, "amd64"), strings.Contains(t, "64"):
		return "64 bits"
	}
	return "32 bits"
}

// dupArch: a arquitetura que separa os grupos: a do registro (x64/x86) e a do nome.
func dupArch(e store.SoftwareEntry) string {
	a := strings.ToLower(strings.TrimSpace(e.Arch))
	switch a {
	case "x64", "amd64":
		a = "64 bits"
	case "x86", "i386":
		a = "32 bits"
	}
	if t := archTag(e.Name); t != "" && t != a {
		if a == "" {
			return t
		}
		return a + " (" + t + " no nome)"
	}
	return a
}

// entryBefore: a ordem dentro da máquina: a instalação para a máquina toda antes, e nela a
// versão mais nova, depois a instalada por último.
func entryBefore(a, b store.SoftwareEntry) int {
	am, bm := a.Scope == "machine", b.Scope == "machine"
	if am != bm {
		if am {
			return -1
		}
		return 1
	}
	return cmp.Or(compareTPVersion(b.Version, a.Version), cmp.Compare(b.InstallDate, a.InstallDate), cmp.Compare(a.Source, b.Source))
}

// groupDuplicates: as entradas da triagem do banco viram os programas duplicados (o mesmo nome
// sem a versão, o mesmo fabricante e a mesma arquitetura, duas ou mais vezes na mesma máquina).
// removable decide, para cada entrada a sair, se o patchd a remove (e por que não).
func groupDuplicates(osID string, entries []store.SoftwareEntry, removable func(store.SoftwareEntry) (bool, string)) []dupProgram {
	type mkey struct{ machine, key, pub, arch string }
	perMachine := map[mkey][]store.SoftwareEntry{}
	names := map[string]map[string]int{} // programa → nome mostrado → máquinas
	for _, e := range entries {
		name := programName(e.Name)
		k := mkey{e.MachineID, strings.ToLower(name), e.Publisher, dupArch(e)}
		perMachine[k] = append(perMachine[k], e)
		pk := k.key + "\x00" + k.pub + "\x00" + k.arch
		if names[pk] == nil {
			names[pk] = map[string]int{}
		}
		names[pk][name]++
	}
	by := map[string]*dupProgram{}
	for k, list := range perMachine {
		if len(list) < 2 {
			continue
		}
		pk := k.key + "\x00" + k.pub + "\x00" + k.arch
		p := by[pk]
		if p == nil {
			p = &dupProgram{OS: osID, Key: k.key, Publisher: k.pub, Arch: k.arch, Combos: map[string]int{}}
			best := 0
			for n, c := range names[pk] {
				if c > best || c == best && n < p.Name {
					best, p.Name = c, n
				}
			}
			by[pk] = p
		}
		slices.SortFunc(list, entryBefore)
		m := dupMachine{MachineID: list[0].MachineID, Hostname: list[0].Hostname}
		others := list
		if list[0].Scope == "machine" {
			keep := list[0]
			m.Keep, others = &keep, list[1:]
		}
		versions := make([]string, 0, len(list))
		readable := true // todas as versões do grupo nesta máquina são comparáveis
		for _, e := range list {
			versions = append(versions, dash(e.Version))
			readable = readable && tpVersionReadable(e.Version)
		}
		p.Combos[strings.Join(versions, " + ")]++
		for _, e := range others {
			d := dupEntry{SoftwareEntry: e}
			switch {
			case m.Keep == nil:
				d.Why = "nenhuma instalação para a máquina toda para ficar no lugar"
			case e.Scope != "machine":
				d.Why = "instalação por usuário: o patchd remove só o que está instalado para a máquina toda"
			case !readable:
				d.Why = "há versões que o patchd não sabe comparar nesta máquina: ele não sabe qual é a mais nova; remova na própria máquina"
			default:
				d.Removable, d.Why = removable(e)
			}
			if d.Removable {
				p.Removable++
			}
			m.Others = append(m.Others, d)
		}
		p.Extra += len(list) - 1
		p.Machines = append(p.Machines, m)
	}
	out := make([]dupProgram, 0, len(by))
	for _, p := range by {
		slices.SortFunc(p.Machines, func(a, b dupMachine) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a.Hostname), strings.ToLower(b.Hostname)), cmp.Compare(a.MachineID, b.MachineID))
		})
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b dupProgram) int {
		return cmp.Or(cmp.Compare(len(b.Machines), len(a.Machines)), cmp.Compare(a.Key, b.Key), cmp.Compare(a.Publisher, b.Publisher), cmp.Compare(a.Arch, b.Arch))
	})
	return out
}

// dupRemovable: a regra de cada entrada a sair: o sistema, a entrada (para a máquina toda, com
// desinstalação silenciosa), o agente que remove e nenhum pedido igual em aberto.
func (a *api) dupRemovable(ctx context.Context, osID string) (func(store.SoftwareEntry) (bool, string), error) {
	if !bulkRemoval(osID) {
		return func(store.SoftwareEntry) (bool, string) { return false, noBulkRemoval }, nil
	}
	return a.uninstallable(ctx)
}

// uninstallable: a regra de cada entrada, em qualquer sistema: o que o job desinstalar tira, o
// agente que remove e nenhum pedido igual em aberto.
func (a *api) uninstallable(ctx context.Context) (func(store.SoftwareEntry) (bool, string), error) {
	able, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityUninstall)
	if err != nil {
		return nil, err
	}
	open, err := a.store.OpenJobPayloads(ctx, jobs.TypeUninstall)
	if err != nil {
		return nil, err
	}
	pending := map[string]bool{} // máquina + chave da entrada com remoção em aberto
	for id, payloads := range open {
		for _, raw := range payloads {
			var j jobs.Job
			if json.Unmarshal([]byte(raw), &j) != nil {
				continue
			}
			if p, err := jobs.ParseUninstallParams(j.Params); err == nil {
				pending[id+"\x00"+p.Key+"\x00"+p.Name] = true
			}
		}
	}
	return func(e store.SoftwareEntry) (bool, string) {
		if err := removableEntry(protocol.Software{Name: e.Name, Version: e.Version, Scope: e.Scope, Uninstall: e.Uninstall, Source: e.Source,
			ProductCode: e.ProductCode}); err != nil {
			return false, err.Error()
		}
		if _, ok := slices.BinarySearch(able, e.MachineID); !ok {
			return false, "o agente desta máquina ainda não remove programas (atualize o agente)"
		}
		if pending[e.MachineID+"\x00"+e.Source+"\x00"+strings.TrimSpace(e.Name)] {
			return false, "remoção já pedida, aguardando a máquina"
		}
		return true, ""
	}, nil
}

// computeDuplicates: a lista nova, do banco. Ela toma o lugar da guardada: quem pediu a remoção volta para a página e vê a de agora.
func (a *api) computeDuplicates(ctx context.Context, osID string) ([]dupProgram, error) {
	entries, _, err := a.dups.of(osID).read(ctx, a.now, func(ctx context.Context) ([]store.SoftwareEntry, error) { return a.store.SoftwareDuplicates(ctx, osID) })
	if err != nil {
		return nil, err
	}
	rule, err := a.dupRemovable(ctx, osID)
	if err != nil {
		return nil, err
	}
	return groupDuplicates(osID, entries, rule), nil
}

// fleetDuplicates: a lista guardada (keptRead) com a regra de agora, a hora da lista, e se há uma mais nova sendo feita.
func (a *api) fleetDuplicates(ctx context.Context, osID string) ([]dupProgram, time.Time, bool, error) {
	entries, at, renewing, err := a.dups.of(osID).get(ctx, a.logger, "programas duplicados", a.now, dupTTL, func(ctx context.Context) ([]store.SoftwareEntry, error) {
		return a.store.SoftwareDuplicates(ctx, osID)
	})
	if err != nil {
		return nil, time.Time{}, false, err
	}
	rule, err := a.dupRemovable(ctx, osID)
	if err != nil {
		return nil, time.Time{}, false, err
	}
	return groupDuplicates(osID, entries, rule), at, renewing, nil
}

// combosText: as combinações mais comuns ("8.0.1 + 6.0.25 (120), ...").
func combosText(c map[string]int, max int) string {
	type kv struct {
		k string
		n int
	}
	var l []kv
	for k, n := range c {
		l = append(l, kv{k, n})
	}
	slices.SortFunc(l, func(a, b kv) int { return cmp.Or(cmp.Compare(b.n, a.n), cmp.Compare(a.k, b.k)) })
	var parts []string
	for _, x := range l[:min(len(l), max)] {
		parts = append(parts, fmt.Sprintf("%s (%d)", x.k, x.n))
	}
	s := strings.Join(parts, ", ")
	if len(l) > max {
		s += fmt.Sprintf(" e mais %d", len(l)-max)
	}
	return s
}

type dupRow struct {
	Name, Publisher, Arch, Combos, Href string
	Machines, Extra, Removable          int
}

type dupsView struct {
	pageBase
	OS, OSLabel     string
	Tabs            []programTab
	Q               string
	Rows            []dupRow
	Programs        int
	Machines, Extra int
	Removable       int
	Shown           string
	Prev, Next      string
	At, ClearHref   string
}

// dupsPage: GET /painel/inventario/duplicados?so=windows&q=&pagina=N.
func (a *api) dupsPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	osID := q.Get("so")
	if programOSLabel(osID) == osID {
		osID = "windows"
	}
	search := texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen)
	v := dupsView{pageBase: a.base(r, "Programas duplicados", "inventario"), OS: osID, OSLabel: programOSLabel(osID), Q: search}
	link := func(o, s string, page int) string {
		u := url.Values{"so": {o}}
		if s != "" {
			u.Set("q", s)
		}
		if page > 1 {
			u.Set("pagina", strconv.Itoa(page))
		}
		return "/painel/inventario/duplicados?" + u.Encode()
	}
	v.ClearHref = link(osID, "", 1)
	for _, o := range programOS {
		v.Tabs = append(v.Tabs, programTab{Label: o.Label, Href: link(o.ID, search, 1), Active: o.ID == osID})
	}
	list, at, renewing, err := a.fleetDuplicates(r.Context(), osID)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "listar os programas duplicados", err)
		return
	}
	v.At = a.stampKept(at, renewing)
	needle := strings.ToLower(search)
	var shown []dupProgram
	machines := map[string]bool{}
	for _, p := range list {
		if needle != "" && !strings.Contains(p.Key, needle) && !strings.Contains(strings.ToLower(p.Publisher), needle) {
			continue
		}
		shown = append(shown, p)
		v.Extra += p.Extra
		v.Removable += p.Removable
		for _, m := range p.Machines {
			machines[m.MachineID] = true
		}
	}
	v.Programs, v.Machines = len(shown), len(machines)
	page, pages := pageOf(q.Get("pagina"), len(shown), dupsPerPage)
	from, to := (page-1)*dupsPerPage, min(page*dupsPerPage, len(shown))
	if len(shown) > 0 {
		v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(shown))
	}
	if page > 1 {
		v.Prev = link(osID, search, page-1)
	}
	if page < pages {
		v.Next = link(osID, search, page+1)
	}
	for _, p := range shown[from:to] {
		v.Rows = append(v.Rows, dupRow{Name: p.Name, Publisher: dash(p.Publisher), Arch: dash(p.Arch), Combos: combosText(p.Combos, 2),
			Href: p.href(), Machines: len(p.Machines), Extra: p.Extra, Removable: p.Removable})
	}
	a.render(w, r, http.StatusOK, "duplicados", v)
}

type dupOtherRow struct {
	Value, Name, Version, Scope, Method, Why string
	Removable                                bool
}

type dupMachineRow struct {
	ID, Name, Href        string
	KeepVersion, KeepName string
	KeepMethod            string
	Others                []dupOtherRow
}

type dupView struct {
	pageBase
	OS, OSLabel, Key, Name, Publisher, Arch string
	BackHref, Self                          string
	NotFound                                bool
	CanRemove                               bool
	Machines                                []dupMachineRow
	Total, Extra, Removable                 int
	Shown, Prev, Next, At                   string
}

// findDup: o programa do pedido na lista.
func findDup(list []dupProgram, osID, key, pub, arch string) (dupProgram, bool) {
	i := slices.IndexFunc(list, func(p dupProgram) bool { return p.OS == osID && p.Key == key && p.Publisher == pub && p.Arch == arch })
	if i < 0 {
		return dupProgram{}, false
	}
	return list[i], true
}

// dupPage: GET /painel/inventario/duplicado?so=&nome=&fab=&arq=&pagina=N.
func (a *api) dupPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	osID, key, pub, arch := q.Get("so"), q.Get("nome"), q.Get("fab"), q.Get("arq")
	v := dupView{pageBase: a.base(r, "Programa duplicado", "inventario"), OS: osID, OSLabel: programOSLabel(osID), Key: key, Publisher: pub,
		Arch: arch, BackHref: "/painel/inventario/duplicados?" + url.Values{"so": {osID}}.Encode()}
	v.Self = "/painel/inventario/duplicado?" + url.Values{"so": {osID}, "nome": {key}, "fab": {pub}, "arq": {arch}}.Encode()
	switch {
	case q.Has("criados"):
		v.Flash = fmt.Sprintf("%s remoção(ões) pedida(s). Cada máquina remove no próximo check-in e manda o inventário; a lista se refaz em até 10 minutos.", numOnly(q.Get("criados")))
		if n := numOnly(q.Get("puladas")); n != "" && n != "0" {
			v.Flash += " " + n + " ficaram de fora (não saem mais pelo patchd ou a máquina saiu do parque)."
		}
	case q.Get("erro") != "":
		v.Error = "Nada foi pedido: " + shortError(q.Get("erro"), 200)
	}
	list, at, renewing, err := a.fleetDuplicates(r.Context(), osID)
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "listar os programas duplicados", err)
		return
	}
	v.At = a.stampKept(at, renewing)
	p, ok := findDup(list, osID, key, pub, arch)
	if !ok {
		v.NotFound = true
		a.render(w, r, http.StatusNotFound, "duplicado", v)
		return
	}
	v.Name, v.Total, v.Extra, v.Removable = p.Name, len(p.Machines), p.Extra, p.Removable
	v.CanRemove = v.Admin && a.jobKey != nil && bulkRemoval(osID) && p.Removable > 0
	page, pages := pageOf(q.Get("pagina"), len(p.Machines), dupsPerPage)
	from, to := (page-1)*dupsPerPage, min(page*dupsPerPage, len(p.Machines))
	v.Shown = fmt.Sprintf("%d–%d de %d", from+1, to, len(p.Machines))
	at2 := func(n int) string { return v.Self + "&pagina=" + strconv.Itoa(n) }
	if page > 1 {
		v.Prev = at2(page - 1)
	}
	if page < pages {
		v.Next = at2(page + 1)
	}
	for _, m := range p.Machines[from:to] {
		row := dupMachineRow{ID: m.MachineID, Name: cmp.Or(m.Hostname, m.MachineID), Href: "/painel/maquinas/" + url.PathEscape(m.MachineID) + "?aba=software"}
		if m.Keep != nil {
			row.KeepVersion, row.KeepName, row.KeepMethod = dash(m.Keep.Version), m.Keep.Name, removalLabel(osID, m.Keep.Uninstall)
		}
		for _, e := range m.Others {
			scope := "máquina"
			if e.Scope == "user" {
				scope = "usuário"
			}
			row.Others = append(row.Others, dupOtherRow{Value: m.MachineID + "|" + e.Source, Name: e.Name, Version: dash(e.Version), Scope: scope,
				Method: removalLabel(osID, e.Uninstall), Why: e.Why, Removable: e.Removable})
		}
		v.Machines = append(v.Machines, row)
	}
	a.render(w, r, http.StatusOK, "duplicado", v)
}

// maxDupText: o maior nome de programa ou de fabricante que volta no endereço.
const maxDupText = 1000

// dupRemoveAction: POST /painel/inventario/duplicado/remover. modo=marcadas leva as entradas
// marcadas (e=máquina|chave); modo=todas, todas as removíveis do programa, desde que a
// contagem (n) seja a que o admin viu. A lista é refeita na hora, do banco: só sai o que ainda
// é duplicado e removível agora.
func (a *api) dupRemoveAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	osID, key, pub, arch := r.PostFormValue("so"), r.PostFormValue("nome"), r.PostFormValue("fab"), r.PostFormValue("arq")
	// O que volta no endereço é cortado: um cabeçalho grande demais viraria uma página de erro do navegador.
	back := "/painel/inventario/duplicado?" + url.Values{"so": {texto80(osID)}, "nome": {texto.Clip(key, maxDupText)}, "fab": {texto.Clip(pub, maxDupText)}, "arq": {texto80(arch)}}.Encode()
	fail := func(why string) {
		http.Redirect(w, r, back+"&"+url.Values{"erro": {why}}.Encode(), http.StatusSeeOther)
	}
	switch {
	case a.jobKey == nil:
		fail("o servidor está sem a chave de jobs")
		return
	case !bulkRemoval(osID):
		fail(noBulkRemoval)
		return
	}
	list, err := a.computeDuplicates(r.Context(), osID)
	if err != nil {
		a.internalError(w, r, "listar os programas duplicados", err)
		return
	}
	p, ok := findDup(list, osID, key, pub, arch)
	if !ok {
		fail("o programa não está mais duplicado em nenhuma máquina")
		return
	}
	var chosen []dupEntry
	switch r.PostFormValue("modo") {
	case "todas":
		if n, err := strconv.Atoi(r.PostFormValue("n")); err != nil || n != p.Removable {
			fail(fmt.Sprintf("a lista mudou desde a página (eram %s removíveis, agora são %d): confira e peça de novo", numOnly(r.PostFormValue("n")), p.Removable))
			return
		}
		for _, m := range p.Machines {
			for _, e := range m.Others {
				if e.Removable {
					chosen = append(chosen, e)
				}
			}
		}
	case "marcadas":
		want := map[string]bool{}
		for _, v := range r.PostForm["e"] {
			want[v] = true
		}
		for _, m := range p.Machines {
			for _, e := range m.Others {
				if e.Removable && want[m.MachineID+"|"+e.Source] {
					chosen = append(chosen, e)
				}
			}
		}
	default:
		fail("pedido inválido")
		return
	}
	switch {
	case len(chosen) == 0:
		fail("nenhuma entrada marcada pode sair agora")
		return
	case len(chosen) > maxDupRemove:
		fail(fmt.Sprintf("são %d remoções; um pedido leva até %d: marque por página", len(chosen), maxDupRemove))
		return
	}
	entries := make([]store.SoftwareEntry, 0, len(chosen))
	for _, e := range chosen {
		entries = append(entries, e.SoftwareEntry)
	}
	created, skipped, err := a.issueUninstalls(r, s, entries, "duplicado")
	if err != nil {
		a.internalError(w, r, "criar os jobs de remoção", err)
		return
	}
	a.audit(r, s, "programa.remover_duplicados", p.Name, fmt.Sprintf("%s · %s · %s: %d remoção(ões) pedida(s), %d de fora (%s)",
		p.Name, dash(p.Publisher), dash(p.Arch), created, skipped, r.PostFormValue("modo")))
	http.Redirect(w, r, fmt.Sprintf("%s&criados=%d&puladas=%d", back, created, skipped), http.StatusSeeOther)
}

// issueUninstalls cria um job desinstalar por entrada (já conferidas pela uninstallable).
// skipped: as que não viraram job (a máquina saiu do parque, a entrada não se remove).
func (a *api) issueUninstalls(r *http.Request, s panel.Session, entries []store.SoftwareEntry, why string) (created, skipped int, err error) {
	for _, e := range entries {
		params, err := uninstallParamsFor(protocol.Software{Name: e.Name, Version: e.Version, Scope: e.Scope, Uninstall: e.Uninstall, Source: e.Source,
			ProductCode: e.ProductCode})
		if err != nil {
			skipped++
			continue
		}
		raw, err := json.Marshal(params)
		if err != nil {
			return created, skipped, err
		}
		rec, err := jobs.Issue(r.Context(), a.store, a.jobKey,
			jobs.Request{MachineID: e.MachineID, Type: jobs.TypeUninstall, TTL: uninstallTTL, By: s.Username, Params: raw}, a.now())
		if errors.Is(err, jobs.ErrMachineUnavailable) {
			skipped++
			continue
		}
		if err != nil {
			return created, skipped, err
		}
		created++
		a.logger.Info("job criado pelo painel", "job_id", rec.ID, "machine_id", e.MachineID, "type", rec.Type, "programa", params.Name,
			"versao", params.Version, "motivo", why, "username", s.Username, "request_id", RequestID(r.Context()))
	}
	return created, skipped, nil
}
