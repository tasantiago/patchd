package api

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
)

// Os Macs do parque (docs/macos.md): a versão de cada um, o que falta, por que não atualiza e o pedido em lote. Tudo vem do
// agente: não depende do módulo do Apple Business.

const (
	macsPath    = "/painel/macs"
	macsPerPage = 50
	// macSilent: sem falar com o servidor há mais que isto, a lista da Apple deste Mac já não diz nada.
	macSilent = 14 * 24 * time.Hour
	// maxMacBatch: quantos Macs num pedido só.
	maxMacBatch = 200
)

// As situações de um Mac, da que mais precisa de alguém à que não precisa de ninguém.
const (
	macNeedsIT  = "ti"
	macOverdue  = "atrasado"
	macToAsk    = "pedir"
	macOnPerson = "pessoa"
	macToAllow  = "aprovar"
	macWorking  = "andamento"
	macUnknown  = "sem-dado"
	macCurrent  = "em-dia"
)

type macSituation struct {
	ID, Label, Sub string
	Pill           string // a classe do rótulo
	Color          string // a do número
}

var macSituations = []macSituation{
	{macNeedsIT, "Precisa da TI", "não deu, ou ninguém pode autorizar", "grave", "v-vermelho"},
	{macOverdue, "Passou do prazo", "vale procurar a pessoa", "grave", "v-vermelho"},
	{macToAsk, "Falta pedir", "pode ir, e ninguém pediu", "atencao", "v-laranja"},
	{macOnPerson, "Com a pessoa", "ela escolhe a hora e autoriza", "atencao", "v-laranja"},
	{macToAllow, "Espera aprovação", "há versão nova, não aprovada em Patch", "sem_dado", "v-cinza"},
	{macWorking, "Em andamento", "o Mac está cuidando", "sem_dado", "v-cinza"},
	{macUnknown, "Sem informação", "sem contato, ou a busca falhou", "sem_dado", "v-cinza"},
	{macCurrent, "Em dia", "a Apple não oferece nada da versão dele", "ok", "v-verde"},
}

func macSituationOf(id string) (macSituation, int) { return findSituation(macSituations, id) }

func findSituation(list []macSituation, id string) (macSituation, int) {
	i := slices.IndexFunc(list, func(s macSituation) bool { return s.ID == id })
	if i < 0 {
		return macSituation{}, -1
	}
	return list[i], i
}

// O disco de um Mac (docs/filevault.md).
const (
	macDiskOpen    = "sem-cifra"
	macDiskNoKey   = "sem-chave"
	macDiskWaiting = "esperando"
	macDiskUnknown = "nao-se-sabe"
	macDiskKept    = "guardada"
)

var macDisks = []macSituation{
	{macDiskOpen, "Sem cifra", "quem levar o Mac lê tudo o que está nele", "grave", "v-vermelho"},
	{macDiskNoKey, "Cifrado, sem a chave", "se a pessoa esquecer a senha, os arquivos se perdem", "atencao", "v-laranja"},
	{macDiskWaiting, "Esperando a pessoa", "o macOS pergunta quando ela entrar de novo na conta", "sem_dado", "v-cinza"},
	{macDiskUnknown, "Sem informação", "o agente ainda não disse", "sem_dado", "v-cinza"},
	{macDiskKept, "Cifrado, chave guardada", "a TI abre o disco se ninguém souber a senha", "ok", "v-verde"},
}

// diskOf: on é o que o agente disse; key, se a guarda tem a chave que vale.
func (m macRow) diskOf(on *bool, key bool) string {
	switch fv := m.State.FileVault; {
	case on == nil:
		return macDiskUnknown
	case *on && key:
		return macDiskKept
	case *on:
		return macDiskNoKey
	case fv != nil && fv.Problem == "":
		return macDiskWaiting
	}
	return macDiskOpen
}

// macRow é um Mac do parque.
type macRow struct {
	E       equip
	Version string
	State   protocol.MacState
	// Offered: a versão nova da mesma linha; Newest: a maior que a Apple oferece a este Mac, também de outra linha.
	Offered, Newest              string
	Approved, Waiting, Exploited int
	Updates                      []jobs.MacUpdate // o sistema, se aprovado
	Small                        []jobs.MacUpdate // o que não é o sistema (Safari, ferramentas): sem CVE no catálogo, quem decide é quem pede
	SmallNames                   []string
	HasScan                      bool
	Problem                      string // a busca falhou
	Old                          bool   // o agente não sabe cuidar da atualização
	Open                         bool   // há um pedido a caminho
	Silent                       time.Duration

	Situation, Text string
	Disk            string   // um de macDisks
	Lacks           []string // de macNeeds: o que falta para cuidar dele de longe
}

// major: "26" de "26.7.5".
func major(v string) string {
	m, _, _ := strings.Cut(v, ".")
	return m
}

func newer(a, b string) bool {
	c, err := version.CompareDotted(a, b)
	return err == nil && c > 0
}

// read preenche o que a lista da Apple e as aprovações dizem.
func (m *macRow) read(rep protocol.PatchScanReport, items []protocol.PendingItem, approvals []store.PatchApproval) {
	s, ok := jobs.MacScan(rep)
	if !ok {
		return
	}
	m.HasScan = true
	if s.Missing == nil {
		m.Problem = "a última busca falhou: " + cmp.Or(s.Error, "sem resposta da Apple")
		return
	}
	m.Newest = m.Version
	for _, u := range s.Missing {
		if u.Package != "macOS" {
			if jobs.MacUpdateFor(u, nil, nil, true) == "" {
				m.Small, m.SmallNames = append(m.Small, jobs.MacUpdate{Label: u.ID, Version: u.FixedVersion}), append(m.SmallNames, macItemName(u))
			}
			continue
		}
		if newer(u.FixedVersion, m.Newest) {
			m.Newest = u.FixedVersion
		}
		if u.Classification != "upgrade" && (m.Offered == "" || newer(u.FixedVersion, m.Offered)) {
			m.Offered = u.FixedVersion
		}
	}
	approved, waiting := splitApproved(items, approvals)
	if m.Offered != "" {
		m.Approved, m.Exploited = countUpTo(approved, m.Offered)
		m.Waiting, _ = countUpTo(waiting, m.Offered)
	}
	m.Updates, _ = jobs.MacUpdatesAll(rep, approved, waiting)
}

func (m *macRow) noOwner() bool {
	return m.State.AppleSilicon != nil && *m.State.AppleSilicon && m.State.Owners != nil && len(m.State.Owners) == 0
}

// judge decide a situação e o que dizer dela.
func (a *api) judgeMac(m *macRow) {
	set := func(id, text string) { m.Situation, m.Text = id, text }
	if u := m.State.Update; u != nil && u.Phase != protocol.MacInstalled {
		text := strings.TrimRight(texto.Capital(a.macOrder(*u).Text), ".") + "."
		switch {
		case u.Phase == protocol.MacFailed, slices.Contains(u.Blockers, protocol.MacBlockNoOwner):
			set(macNeedsIT, text)
		case u.Phase != protocol.MacPerson:
			set(macWorking, text)
		case u.Deadline != nil && a.now().After(*u.Deadline):
			set(macOverdue, text)
		default:
			set(macOnPerson, text)
		}
		return
	}
	also := ""
	if len(m.SmallNames) > 0 {
		also = " Também falta " + strings.Join(m.SmallNames, ", ") + ", sem reiniciar."
	}
	switch {
	case m.Open:
		set(macWorking, "Pedido feito; o Mac o recebe no próximo contato.")
	case m.Silent > macSilent:
		set(macUnknown, "Sem contato "+ago(m.Silent)+".")
	case !m.HasScan:
		set(macUnknown, "Ainda não fez a busca de atualizações.")
	case m.Problem != "":
		set(macUnknown, texto.Capital(m.Problem)+".")
	case m.Offered != "" && m.noOwner():
		set(macNeedsIT, "Falta o macOS "+m.Offered+", e nenhuma conta deste Mac pode autorizar: nenhuma tem o token seguro.")
	case len(m.Updates)+len(m.Small) > 0 && m.Old:
		set(macNeedsIT, "O agente deste Mac ainda não cuida da atualização do macOS: atualize o agente.")
	case len(m.Updates) > 0:
		set(macToAsk, "Falta o macOS "+m.Offered+": "+cveText(m.Approved, m.Exploited)+"."+also)
	case m.Offered != "" && m.Waiting == 0:
		set(macToAllow, "O macOS "+m.Offered+" saiu, e o catálogo ainda não diz o que ele corrige."+also)
	case m.Offered != "":
		set(macToAllow, "O macOS "+m.Offered+" corrige "+counted(m.Waiting, "CVE que ainda não foi aprovada", "CVEs que ainda não foram aprovadas")+" em Patch."+also)
	case len(m.Small) > 0:
		set(macToAsk, "Falta "+strings.Join(m.SmallNames, ", ")+", sem reiniciar.")
	default:
		set(macCurrent, "Nada a instalar.")
	}
}

// counted: "1 CVE aprovada", "3 CVEs aprovadas".
func counted(n int, one, many string) string { return strconv.Itoa(n) + " " + plural(n, one, many) }

func cveText(n, exploited int) string {
	s := counted(n, "CVE aprovada", "CVEs aprovadas")
	if exploited > 0 {
		s += ", " + counted(exploited, "com exploração conhecida", "com exploração conhecida")
	}
	return s
}

// fleetMacs lê os Macs do parque e julga cada um.
func (a *api) fleetMacs(ctx context.Context) ([]macRow, error) {
	all, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	rows := slices.DeleteFunc(slices.Clone(all), func(r store.InventoryRow) bool {
		return !macOSName(r.OSName) && (r.State == nil || r.State.Mac == nil)
	})
	if len(rows) == 0 {
		return nil, nil
	}
	now := a.now()
	eq := buildEquip(rows, now)
	if assets, err := a.assetMap(ctx); err == nil {
		withAssets(eq, assets)
	}
	ids := make([]string, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	scans, err := a.store.LatestScans(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("ler as buscas: %w", err)
	}
	approvals, err := a.store.PatchApprovals(ctx)
	if err != nil {
		return nil, fmt.Errorf("ler as aprovações: %w", err)
	}
	able, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityMacUpdate)
	if err != nil {
		return nil, fmt.Errorf("ler o que os agentes sabem fazer: %w", err)
	}
	open, err := a.store.OpenJobPayloads(ctx, jobs.TypeMacUpdate)
	if err != nil {
		return nil, fmt.Errorf("ler os pedidos abertos: %w", err)
	}
	disks := map[string]*bool{}
	postures, err := a.store.Postures(ctx)
	if err != nil {
		return nil, fmt.Errorf("ler a segurança dos computadores: %w", err)
	}
	for _, p := range postures {
		for _, v := range p.Data.Volumes {
			if v.System {
				disks[p.MachineID] = v.Encrypted
			}
		}
	}
	guarded, err := a.store.ActiveDiskKeys(ctx)
	if err != nil {
		return nil, fmt.Errorf("ler as chaves do FileVault: %w", err)
	}
	kept := map[string]bool{}
	for _, k := range guarded {
		kept[k.MachineID] = true
	}
	current, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityMacAlone)
	if err != nil {
		return nil, fmt.Errorf("ler o que os agentes sabem fazer: %w", err)
	}
	latest, err := a.store.LocalAdminLatest(ctx)
	if err != nil {
		return nil, fmt.Errorf("ler a guarda das contas de suporte: %w", err)
	}
	account := a.localAdminMac()
	support := macSupportKept(latest, account)
	items := map[string][]protocol.PendingItem{}
	if a.compliance != nil {
		list, err := a.complianceItems(ctx)
		if err != nil {
			return nil, fmt.Errorf("avaliar o parque: %w", err)
		}
		for _, x := range list {
			items[x.MachineID] = x.Items
		}
	}
	out := make([]macRow, len(rows))
	for i, r := range rows {
		m := macRow{E: eq[i], Version: r.OSVersion, Old: !slices.Contains(able, r.ID), Open: len(open[r.ID]) > 0, Silent: now.Sub(r.LastSeenAt)}
		if r.State != nil && r.State.Mac != nil {
			m.State = *r.State.Mac
		}
		if rep, ok := scans[r.ID]; ok {
			m.read(rep, items[r.ID], approvals)
		}
		m.Disk = m.diskOf(disks[r.ID], kept[r.ID])
		m.Lacks = macFacts{State: m.State, Current: slices.Contains(current, r.ID), Account: account, Kept: support[r.ID], Disk: m.Disk}.lacks()
		a.judgeMac(&m)
		out[i] = m
	}
	return out, nil
}

type macsQuery struct {
	Situation, Version, Disk, Need, Q string
	Page                              int
}

func parseMacsQuery(v url.Values) macsQuery {
	q := macsQuery{Q: texto.Clip(strings.TrimSpace(v.Get("q")), maxSearchLen), Version: texto.Clip(strings.TrimSpace(v.Get("versao")), 20), Page: 1}
	if _, i := macSituationOf(v.Get("situacao")); i >= 0 {
		q.Situation = v.Get("situacao")
	}
	if _, i := findSituation(macDisks, v.Get("disco")); i >= 0 {
		q.Disk = v.Get("disco")
	}
	if _, i := macNeedOf(v.Get("falta")); i >= 0 {
		q.Need = v.Get("falta")
	}
	if n, _ := strconv.Atoi(v.Get("pagina")); n > 1 {
		q.Page = n
	}
	return q
}

func (q macsQuery) href(path string) string {
	v := url.Values{}
	for k, s := range map[string]string{"situacao": q.Situation, "versao": q.Version, "disco": q.Disk, "falta": q.Need, "q": q.Q} {
		if s != "" {
			v.Set(k, s)
		}
	}
	if q.Page > 1 {
		v.Set("pagina", strconv.Itoa(q.Page))
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

// filter: as linhas do filtro, quem mais precisa de alguém primeiro.
func (q macsQuery) filter(all []macRow) []macRow {
	needle := strings.ToLower(q.Q)
	out := []macRow{}
	for _, m := range all {
		if q.Situation != "" && m.Situation != q.Situation || q.Version != "" && m.Version != q.Version || q.Disk != "" && m.Disk != q.Disk || q.Need != "" && !slices.Contains(m.Lacks, q.Need) {
			continue
		}
		if needle != "" && !slices.ContainsFunc(m.E.texts("todos"), func(s string) bool { return strings.Contains(strings.ToLower(s), needle) }) {
			continue
		}
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b macRow) int {
		_, i := macSituationOf(a.Situation)
		_, j := macSituationOf(b.Situation)
		return cmp.Or(cmp.Compare(i, j), cmp.Compare(strings.ToLower(a.E.Name), strings.ToLower(b.E.Name)))
	})
	return out
}

type macKPI struct {
	Label, Sub, Href, Class string
	N                       int
	Active                  bool
}

type macVersionRow struct {
	Version, Href string
	N, Pct        int
	Active        bool
}

type macListRow struct {
	ID, Name, Model, Local, User, Version, Offered, Newest, Chip, Seen string
	Situation, Disk                                                    macSituation
	Text                                                               string
	Notes                                                              []string
	Lacks                                                              string
	CanAsk                                                             bool
}

type macsView struct {
	pageBase
	Total      int
	KPIs       []macKPI
	Versions   []macVersionRow
	Disks      []macKPI
	Needs      []macKPI
	Ready      int
	Rows       []macListRow
	Found      int
	Range      string
	Prev, Next string
	Q          macsQuery
	Filter     string
	CSV        string
	CanAsk     bool
	Days       []int
	Day        int
	Flash      string
	FlashBad   bool
	Support    macSupportView
	// Os programas dos Macs (tpmac.go): quantos o patchd atualiza, os que esperam aprovação e os Macs com algum atrasado.
	ProgTotal, ProgWaiting, ProgBehind int
}

func (a *api) macListRow(m macRow) macListRow {
	s, _ := macSituationOf(m.Situation)
	d, _ := findSituation(macDisks, m.Disk)
	r := macListRow{ID: m.E.ID, Name: cmp.Or(m.E.Name, short(m.E.ID)), Model: m.E.Model, Local: m.E.localText(), Version: cmp.Or(m.Version, "—"), Offered: m.Offered,
		Seen: ago(m.Silent), Situation: s, Disk: d, Text: m.Text, CanAsk: m.Situation == macToAsk}
	if len(m.E.Users) > 0 {
		r.User = cmp.Or(m.E.Users[0].DisplayName, m.E.Users[0].Account)
	}
	if v := m.State.AppleSilicon; v != nil {
		if r.Chip = "Intel"; *v {
			r.Chip = "Apple Silicon"
		}
	}
	if major(m.Newest) != major(m.Version) {
		r.Newest = m.Newest
	}
	if au := m.State.Auto; au != nil {
		if au.Security != nil && !*au.Security {
			r.Notes = append(r.Notes, "proteções rápidas da Apple desligadas")
		}
		if au.Check != nil && !*au.Check {
			r.Notes = append(r.Notes, "não procura atualização sozinho")
		}
	}
	r.Lacks = lacksText(m.Lacks)
	return r
}

// macsPage: GET /painel/macs.
func (a *api) macsPage(w http.ResponseWriter, r *http.Request) {
	v := macsView{pageBase: a.base(r, "Macs", "macs"), Q: parseMacsQuery(r.URL.Query()), Days: macDayOptions, Day: a.macDays()}
	all, err := a.fleetMacs(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os Macs", err)
		return
	}
	v.Total = len(all)
	per, versions, disks, needs := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	for _, m := range all {
		per[m.Situation]++
		versions[m.Version]++
		disks[m.Disk]++
		for _, id := range m.Lacks {
			needs[id]++
		}
		if len(m.Lacks) == 0 {
			v.Ready++
		}
	}
	for _, n := range macNeeds {
		if needs[n.ID] > 0 || v.Q.Need == n.ID {
			v.Needs = append(v.Needs, macKPI{Label: n.Lack, Sub: n.Why, Class: "v-laranja", N: needs[n.ID], Href: macsQuery{Need: n.ID}.href(macsPath) + "#lista", Active: v.Q.Need == n.ID})
		}
	}
	for _, d := range macDisks {
		v.Disks = append(v.Disks, macKPI{Label: d.Label, Sub: d.Sub, Class: d.Color, N: disks[d.ID], Href: macsQuery{Disk: d.ID}.href(macsPath) + "#lista", Active: v.Q.Disk == d.ID})
	}
	for _, s := range macSituations {
		v.KPIs = append(v.KPIs, macKPI{Label: s.Label, Sub: s.Sub, Class: s.Color, N: per[s.ID], Href: macsQuery{Situation: s.ID}.href(macsPath) + "#lista", Active: v.Q.Situation == s.ID})
	}
	for ver, n := range versions {
		v.Versions = append(v.Versions, macVersionRow{Version: cmp.Or(ver, "não informada"), Href: macsQuery{Version: ver}.href(macsPath) + "#lista", N: n, Pct: n * 100 / len(all), Active: ver != "" && v.Q.Version == ver})
	}
	slices.SortFunc(v.Versions, func(a, b macVersionRow) int {
		if c, err := version.CompareDotted(b.Version, a.Version); err == nil && c != 0 {
			return c
		}
		return cmp.Compare(b.Version, a.Version)
	})
	found := v.Q.filter(all)
	v.Found = len(found)
	pages := max(1, (len(found)+macsPerPage-1)/macsPerPage)
	v.Q.Page = min(v.Q.Page, pages)
	from, to := (v.Q.Page-1)*macsPerPage, min(v.Q.Page*macsPerPage, len(found))
	for _, m := range found[from:to] {
		row := a.macListRow(m)
		row.CanAsk = row.CanAsk && v.Admin && a.jobKey != nil
		v.CanAsk = v.CanAsk || row.CanAsk
		v.Rows = append(v.Rows, row)
	}
	if len(found) > 0 {
		v.Range = fmt.Sprintf("%d–%d de %d", from+1, to, len(found))
	}
	link := func(p int) string { q := v.Q; q.Page = p; return q.href(macsPath) }
	if v.Q.Page > 1 {
		v.Prev = link(v.Q.Page - 1)
	}
	if v.Q.Page < pages {
		v.Next = link(v.Q.Page + 1)
	}
	v.CSV = macsQuery{Situation: v.Q.Situation, Version: v.Q.Version, Disk: v.Q.Disk, Need: v.Q.Need, Q: v.Q.Q}.href(macsPath + ".csv")
	v.Filter = v.Q.text()
	programs, err := a.macPrograms(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os programas dos Macs", err)
		return
	}
	v.ProgTotal = len(programs)
	v.ProgWaiting, v.ProgBehind = macProgramCounts(programs)
	if v.Support, err = a.macSupportViewOf(r.Context(), v.Admin && len(all) > 0, all); err != nil {
		a.internalError(w, r, "ler a conta de suporte dos Macs", err)
		return
	}
	if v.Flash, v.FlashBad = macsFlash(r.URL.Query()); v.Flash == "" {
		v.Flash, v.FlashBad = macSupportFlash(r.URL.Query())
	}
	a.render(w, r, http.StatusOK, "macs", v)
}

// text: o filtro em palavras.
func (q macsQuery) text() string {
	var parts []string
	if s, i := macSituationOf(q.Situation); i >= 0 {
		parts = append(parts, strings.ToLower(s.Label))
	}
	if q.Version != "" {
		parts = append(parts, "macOS "+q.Version)
	}
	if d, i := findSituation(macDisks, q.Disk); i >= 0 {
		parts = append(parts, "disco: "+strings.ToLower(d.Label))
	}
	if n, i := macNeedOf(q.Need); i >= 0 {
		parts = append(parts, "falta: "+n.Short)
	}
	if q.Q != "" {
		parts = append(parts, "“"+q.Q+"”")
	}
	return strings.Join(parts, " · ")
}

// macsCSV: GET /painel/macs.csv, com o mesmo filtro.
func (a *api) macsCSV(w http.ResponseWriter, r *http.Request) {
	all, err := a.fleetMacs(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os Macs", err)
		return
	}
	header := []string{"id", "computador", "modelo", "chip", "local", "usuario", "macos", "versao_oferecida", "maior_versao_para_o_modelo", "situacao", "detalhe",
		"outras_atualizacoes", "cves_aprovadas", "cves_exploradas", "cves_a_aprovar", "quem_autoriza", "prazo_utc", "visto_em_utc", "disco", "falta_para_cuidar_de_longe"}
	found := parseMacsQuery(r.URL.Query()).filter(all)
	data := make([][]string, 0, len(found))
	for _, m := range found {
		l := a.macListRow(m)
		owners, due := "", ""
		switch {
		case m.State.AppleSilicon != nil && !*m.State.AppleSilicon:
			owners = "não precisa"
		case m.State.Owners != nil:
			owners = cmp.Or(strings.Join(m.State.Owners, " "), "ninguém")
		}
		if u := m.State.Update; u != nil && u.Deadline != nil {
			due = export.When(*u.Deadline)
		}
		data = append(data, []string{l.ID, l.Name, l.Model, l.Chip, l.Local, l.User, m.Version, m.Offered, m.Newest, l.Situation.Label, l.Text, strings.Join(m.SmallNames, ", "),
			strconv.Itoa(m.Approved), strconv.Itoa(m.Exploited), strconv.Itoa(m.Waiting), owners, due, export.When(m.E.LastSeen), l.Disk.Label, l.Lacks})
	}
	a.sendCSV(w, r, "patchd-macs-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

// macsOrder: POST /painel/macs/atualizar: a encomenda dos Macs marcados, com tudo o que está aprovado para cada um.
func (a *api) macsOrder(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "formulário inválido", http.StatusBadRequest)
		return
	}
	back := url.Values{"situacao": {macToAsk}}
	stop := func(code string) {
		back.Set("erro", code)
		http.Redirect(w, r, macsPath+"?"+back.Encode(), http.StatusSeeOther)
	}
	chosen, when := r.PostForm["mac"], r.PostFormValue("quando")
	days, _ := strconv.Atoi(r.PostFormValue("prazo"))
	switch {
	case a.jobKey == nil:
		stop("sem-chave")
		return
	case len(chosen) == 0:
		stop("nada-marcado")
		return
	case len(chosen) > maxMacBatch:
		stop("muitos")
		return
	case when != "agora" && when != "janela":
		stop("quando")
		return
	case !slices.Contains(macDayOptions, days):
		stop("macos-prazo")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	all, err := a.fleetMacs(ctx) // a página pode ter ficado velha: só vai quem ainda falta pedir
	if err != nil {
		a.internalError(w, r, "ler os Macs", err)
		return
	}
	made, count := 0, map[string]int{}
	for _, m := range all {
		if !slices.Contains(chosen, m.E.ID) {
			continue
		}
		if m.Situation != macToAsk {
			count["mudou"]++
			continue
		}
		updates := m.Updates
		if r.PostFormValue("pequenas") == "1" {
			updates = append(slices.Clone(updates), m.Small...)
		}
		if len(updates) == 0 {
			count["pequenas"]++
			continue
		}
		_, code, err := a.orderMac(r, s, m.E.ID, updates, macOrderWant{Days: days, Window: when == "janela", Alone: r.PostFormValue("sozinho") == "1"})
		if err != nil {
			a.internalError(w, r, "criar os pedidos dos Macs", err)
			return
		}
		if code != "" {
			count[code]++
			continue
		}
		made++
	}
	back = url.Values{"pedidos": {strconv.Itoa(made)}}
	for code, n := range count {
		back.Set(code, strconv.Itoa(n))
	}
	http.Redirect(w, r, macsPath+"?"+back.Encode(), http.StatusSeeOther)
}

// macsFlash: o resultado do pedido em lote.
func macsFlash(v url.Values) (text string, bad bool) {
	switch v.Get("erro") {
	case "":
	case "nada-marcado":
		return "Nenhum Mac marcado.", true
	case "muitos":
		return fmt.Sprintf("Marque até %d Macs por vez.", maxMacBatch), true
	case "sem-chave":
		return "O servidor está sem a chave dos jobs: nada foi pedido.", true
	default:
		return "Escolha quando e o prazo, e peça de novo.", true
	}
	if !v.Has("pedidos") {
		return "", false
	}
	num := func(k string) int { n, _ := strconv.Atoi(v.Get(k)); return min(max(n, 0), maxMacBatch) }
	n := num("pedidos")
	switch n {
	case 0:
		text, bad = "Nenhum pedido feito.", true
	case 1:
		text = "Pedido feito para 1 Mac. Ele o recebe no próximo contato."
	default:
		text = fmt.Sprintf("Pedido feito para %d Macs. Cada um o recebe no próximo contato.", n)
	}
	if k := num("sem-janela"); k > 0 {
		text += " " + counted(k, "ficou de fora: o prédio dele não tem janela de manutenção.", "ficaram de fora: o prédio deles não tem janela de manutenção.")
	}
	if k := num("pequenas"); k > 0 {
		text += " " + counted(k, "só tinha o que não reinicia, e isso ficou desmarcado.", "só tinham o que não reinicia, e isso ficou desmarcado.")
	}
	if k := num("mudou") + num("macos-nada"); k > 0 {
		text += " " + counted(k, "já não precisava.", "já não precisavam.")
	}
	return text, bad
}

const macsCSS = `
.mac-sit{min-width:17rem}
`

func init() {
	template.Must(pages.New("macs").Parse(`{{template "topo" .}}
<h1>{{.Title}}</h1>
<p class="muted">Cada Mac, a versão dele, o que falta e por que ainda não atualizou. Vem do agente: não precisa do Apple Business nem de MDM.</p>
{{if .Flash}}<p class="aviso {{if .FlashBad}}erro{{else}}ok{{end}}" role="status">{{.Flash}}</p>{{end}}
{{if .Total}}<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
<div class="card" id="cuidar-de-longe"><div class="card-cab"><h2>Cuidar de longe</h2><span class="muted">sem o Apple Business: {{.Ready}} de {{.Total}} {{if eq .Total 1}}Mac pronto{{else}}Macs prontos{{end}}</span></div>{{if .Needs}}<div class="tabela"><table><thead><tr><th>O que falta</th><th>Macs</th><th>Sem isso</th></tr></thead><tbody>
{{range .Needs}}<tr{{if .Active}} class="seg-ativo"{{end}}><td>{{if .N}}<a href="{{.Href}}">{{.Label}}</a>{{else}}{{.Label}}{{end}}</td><td class="num {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</td><td>{{.Sub}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nada falta em nenhum: a TI cuida de todos sem ir até eles.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Disco dos Macs</h2><span class="muted">o FileVault, sem MDM: ligue e guarde a chave na aba Segurança de cada um{{if .Admin}}, ou peça a todos em <a href="/painel/configuracao?aba=parametros">Parâmetros</a>{{end}}</span></div><div class="tabela"><table><thead><tr><th>Disco</th><th>Macs</th><th>O que quer dizer</th></tr></thead><tbody>
{{range .Disks}}<tr{{if .Active}} class="seg-ativo"{{end}}><td class="nowrap">{{if .N}}<a href="{{.Href}}">{{.Label}}</a>{{else}}{{.Label}}{{end}}</td><td class="num {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</td><td>{{.Sub}}</td></tr>{{end}}</tbody></table></div></div>
{{template "macs-programas-resumo" .}}
{{template "conta-de-suporte" .Support}}
<div class="card"><div class="card-cab"><h2>Versões do macOS</h2><span class="muted">{{.Total}} {{if eq .Total 1}}Mac{{else}}Macs{{end}}</span></div><div class="tabela"><table><thead><tr><th>Versão</th><th>Macs</th><th>Do total</th></tr></thead><tbody>
{{range .Versions}}<tr{{if .Active}} class="seg-ativo"{{end}}><td><a href="{{.Href}}">{{.Version}}</a></td><td class="num">{{.N}}</td><td><span class="barra" role="img" aria-label="{{.Pct}}%"><span class="w{{.Pct}}"></span></span> {{.Pct}}%</td></tr>{{end}}</tbody></table></div></div>
<div class="card" id="lista"><div class="card-cab"><h2>Macs{{if .Filter}} · {{.Filter}}{{end}} <span class="muted">({{.Found}})</span></h2><span class="grupo-btn">{{if .Filter}}<a class="btn" href="/painel/macs">Limpar filtro</a>{{end}}<a class="btn" href="{{.CSV}}">CSV</a></span></div>
<form class="seg-busca" method="get" action="/painel/macs">{{if .Q.Situation}}<input type="hidden" name="situacao" value="{{.Q.Situation}}">{{end}}{{if .Q.Version}}<input type="hidden" name="versao" value="{{.Q.Version}}">{{end}}{{if .Q.Disk}}<input type="hidden" name="disco" value="{{.Q.Disk}}">{{end}}{{if .Q.Need}}<input type="hidden" name="falta" value="{{.Q.Need}}">{{end}}<input type="search" name="q" value="{{.Q.Q}}" maxlength="100" placeholder="nome, usuário, serial, modelo, local" aria-label="buscar na lista"><button class="sec" type="submit">Buscar</button></form>
{{if .Rows}}{{if .CanAsk}}<form method="post" action="/painel/macs/atualizar">{{end}}<div class="tabela"><table><thead><tr>{{if .CanAsk}}<th>Pedir</th>{{end}}<th>Mac</th><th>Pessoa</th><th>macOS</th><th>Situação</th><th>Disco</th><th>Contato</th></tr></thead><tbody>
{{range .Rows}}<tr>{{if $.CanAsk}}<td>{{if .CanAsk}}<input type="checkbox" name="mac" value="{{.ID}}" aria-label="pedir a atualização de {{.Name}}">{{end}}</td>{{end}}<td><a href="/painel/maquinas/{{.ID}}?aba=pendencias#macos">{{.Name}}</a><br><small class="muted">{{if .Model}}{{.Model}}{{end}}{{if and .Model .Chip}} · {{end}}{{.Chip}}</small></td>
<td>{{if .User}}{{.User}}{{else}}—{{end}}{{if .Local}}<br><small class="muted">{{.Local}}</small>{{end}}</td>
<td class="nowrap">{{.Version}}{{if .Offered}} → <b>{{.Offered}}</b>{{end}}{{if .Newest}}<br><small class="muted">aceita a {{.Newest}}</small>{{end}}</td>
<td class="mac-sit"><span class="nivel-pill {{.Situation.Pill}}">{{.Situation.Label}}</span> {{.Text}}{{range .Notes}}<br><small class="muted">{{.}}</small>{{end}}{{if .Lacks}}<br><small class="muted">Para cuidar de longe, falta: {{.Lacks}}</small>{{end}}</td><td><a href="/painel/maquinas/{{.ID}}?aba=seguranca#filevault"><span class="nivel-pill {{.Disk.Pill}}">{{.Disk.Label}}</span></a></td><td class="nowrap">{{.Seen}}</td></tr>{{end}}</tbody></table></div>
{{if .CanAsk}}<div class="lote"><label><input type="radio" name="quando" value="agora" checked> agora</label><label><input type="radio" name="quando" value="janela"> na próxima janela do prédio</label>
<label><input type="checkbox" name="pequenas" value="1" checked> leva também o que não reinicia (Safari e ferramentas da Apple)</label>
<label><input type="checkbox" name="sozinho" value="1"> podem instalar e reiniciar sozinhos, se ninguém estiver com a sessão aberta (os Macs com Intel, e os com Apple Silicon em que a conta de suporte autoriza)</label>
<label>A pessoa escolhe a hora em até <select name="prazo">{{$day := .Day}}{{range .Days}}<option value="{{.}}"{{if eq . $day}} selected{{end}}>{{.}} dias</option>{{end}}</select></label>
<button type="submit">Pedir a atualização dos marcados</button><span class="muted">Do sistema, vai só a versão aprovada para cada Mac. Para o parque todo, com piloto e etapas, use uma <a href="/painel/campanhas">campanha</a>.</span></div></form>{{end}}
<p class="paginas"><span class="muted">{{.Range}}</span>{{if .Prev}} <a class="btn sec" href="{{.Prev}}#lista">Anterior</a>{{end}}{{if .Next}} <a class="btn sec" href="{{.Next}}#lista">Próxima</a>{{end}}</p>
{{else}}<p class="vazio"><strong>Nenhum Mac aqui</strong>Nada no filtro escolhido.</p>{{end}}</div>
{{else}}<p class="vazio"><strong>Nenhum Mac no parque</strong>Quando um Mac com o agente fizer o primeiro contato, ele aparece aqui.</p>{{end}}
{{template "fim" .}}`))
}
