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
	"github.com/tasantiago/patchd/internal/linuxlife"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os computadores com Linux num lugar só (docs/linux.md): a situação de cada um e o motivo, até quando cada versão recebe correções e o que
// falta para a TI cuidar deles sem ir até eles.

const (
	linuxPath    = "/painel/linux"
	linuxPerPage = 50
)

// As situações, da que mais precisa de alguém à que não precisa de ninguém. São as macSituation dos Macs, com outros nomes.
const (
	linuxNeedsIT = "ti"
	linuxEnded   = "fim"
	linuxReboot  = "reiniciar"
	linuxUpdate  = "atualizar"
	linuxToAllow = "aprovar"
	linuxUnknown = "sem-dado"
	linuxCurrent = "em-dia"
)

var linuxSituations = []macSituation{
	{linuxNeedsIT, "Precisa da TI", "nada instala nem atualiza até alguém olhar", "grave", "v-vermelho"},
	{linuxEnded, "Fim do suporte", "a distribuição não manda mais correções", "grave", "v-vermelho"},
	{linuxReboot, "Falta reiniciar", "a correção já está lá, e só vale depois", "atencao", "v-laranja"},
	{linuxUpdate, "Falta atualizar", "já aprovado em Patch", "atencao", "v-laranja"},
	{linuxToAllow, "Espera aprovação", "há correção nova, não aprovada em Patch", "sem_dado", "v-cinza"},
	{linuxUnknown, "Sem informação", "sem contato, ou sem a busca", "sem_dado", "v-cinza"},
	{linuxCurrent, "Em dia", "nada a instalar", "ok", "v-verde"},
}

// linuxNeed: o que falta para cuidar de um computador de longe.
type linuxNeed struct {
	ID, Short, Lack, Why string
	Action, Href         string // o que resolve em todos de uma vez, para o administrador
}

const (
	linuxNeedAgent  = "agente"
	linuxNeedTell   = "avisos"
	linuxNeedScreen = "tela"
)

var linuxNeeds = []linuxNeed{
	{linuxNeedAgent, "agente atual", "O agente é anterior", "ele não instala programas nem informa tudo o que está aqui; ele se atualiza sozinho quando há versão nova publicada", "", ""},
	{linuxNeedTell, "zenity, a janela de avisos", "Sem a janela de avisos (zenity)", "o recado, a pergunta do terminal e o aviso de reinício não aparecem para a pessoa", "Instalar em todos",
		"/painel/campanhas?tipo=instalar&programa=zenity#nova"},
	{linuxNeedScreen, "o leitor da tela do GNOME", "Sem o leitor da tela do GNOME", "a Tela remota não abre na sessão Wayland do GNOME, a padrão do Ubuntu e do Fedora", "Instalar em todos",
		"/painel/campanhas?tipo=instalar&programa=leitor-da-tela#nova"},
}

func linuxNeedOf(id string) (linuxNeed, bool) {
	i := slices.IndexFunc(linuxNeeds, func(n linuxNeed) bool { return n.ID == id })
	if i < 0 {
		return linuxNeed{}, false
	}
	return linuxNeeds[i], true
}

// linuxRow é um computador com Linux.
type linuxRow struct {
	E         equip
	State     *protocol.LinuxState // nil: agente anterior
	Release   string               // "Rocky Linux 9"
	Life      linuxlife.Status
	HasScan   bool
	Problem   string // a busca falhou
	Reboot    bool
	Boot      *time.Time
	Approved  int
	Waiting   int
	Exploited int // dos dois, com exploração conhecida
	Silent    time.Duration
	Lacks     []string
	Situation string
	Text      string
}

// trouble: o que está quebrado no gerenciador de pacotes, em palavras; vazio: nada.
func linuxTrouble(s *protocol.LinuxState) string {
	if s == nil || s.Packages == nil {
		return ""
	}
	p := s.Packages
	switch {
	case p.Problem != "":
		return "a lista de pacotes instalados está com defeito: " + p.Problem
	case len(p.Broken) > 0:
		return "instalação pela metade: " + strings.Join(p.Broken, ", ")
	}
	return "faltam " + counted(p.Missing, "dependência", "dependências") + " de programas instalados"
}

func (m *linuxRow) judge() {
	set := func(id, text string) { m.Situation, m.Text = id, text }
	known := ""
	if m.Exploited > 0 {
		known = ", " + strconv.Itoa(m.Exploited) + " com exploração conhecida"
	}
	also := ""
	if m.Approved > 0 {
		also = " Também " + plural(m.Approved, "falta uma correção aprovada", "faltam "+strconv.Itoa(m.Approved)+" correções aprovadas") + "."
	}
	switch trouble := linuxTrouble(m.State); {
	case m.Silent > macSilent:
		set(linuxUnknown, "Sem contato "+ago(m.Silent)+".")
	case trouble != "":
		set(linuxNeedsIT, "O gerenciador de pacotes está quebrado: "+trouble+".")
	case m.Problem != "":
		set(linuxNeedsIT, "A última busca de atualizações falhou: "+m.Problem)
	case m.Life.Kind == linuxlife.Ended:
		set(linuxEnded, texto.Capital(m.Life.Text)+".")
	case !m.HasScan:
		set(linuxUnknown, "Ainda não fez a busca de atualizações.")
	case m.Reboot:
		text := "Atualizado, e esperando reiniciar."
		if m.Boot != nil {
			text = "Atualizado, e esperando reiniciar. Ligado desde " + m.Boot.Format("02/01") + "."
		}
		set(linuxReboot, text+also)
	case m.Approved > 0:
		set(linuxUpdate, texto.Capital(plural(m.Approved, "falta uma correção aprovada", "faltam "+strconv.Itoa(m.Approved)+" correções aprovadas"))+known+".")
	case m.Waiting > 0:
		set(linuxToAllow, texto.Capital(counted(m.Waiting, "correção espera", "correções esperam"))+" aprovação em Patch"+known+".")
	default:
		set(linuxCurrent, "Nada a instalar.")
	}
}

// fleetLinux lê os computadores com Linux do parque e julga cada um.
func (a *api) fleetLinux(ctx context.Context) ([]linuxRow, error) {
	all, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	rows := slices.DeleteFunc(slices.Clone(all), func(r store.InventoryRow) bool {
		return !linuxOSName(r.OSName) && (r.State == nil || r.State.Linux == nil)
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
	able, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityLinuxInstall)
	if err != nil {
		return nil, fmt.Errorf("ler o que os agentes sabem fazer: %w", err)
	}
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
	out := make([]linuxRow, len(rows))
	for i, r := range rows {
		m := linuxRow{E: eq[i], Release: linuxlife.Release(r.OSName, r.OSVersion), Silent: now.Sub(r.LastSeenAt)}
		if r.State != nil {
			m.State = r.State.Linux
		}
		m.Life = linuxlife.Of(r.OSName, r.OSVersion, m.State, now)
		if rep, ok := scans[r.ID]; ok {
			m.HasScan = true
			for _, s := range rep.Scans {
				if s.Error != "" && s.Missing == nil {
					m.Problem = strings.TrimRight(texto.Clip(texto.Clean(s.Error), 300), ". ") + "."
				}
			}
			if b := rep.Reboot; b != nil {
				m.Reboot, m.Boot = b.Pending != nil && *b.Pending, b.LastBoot
			}
		}
		approved, waiting := splitApproved(items[r.ID], approvals)
		m.Approved, m.Waiting = len(approved), len(waiting)
		for _, it := range items[r.ID] {
			if it.Exploited {
				m.Exploited++
			}
		}
		if m.State == nil || !slices.Contains(able, r.ID) {
			m.Lacks = append(m.Lacks, linuxNeedAgent)
		} else if m.State.CanTell != nil && !*m.State.CanTell {
			m.Lacks = append(m.Lacks, linuxNeedTell)
		} else if m.State.ScreenBlock == protocol.ScreenBlockReader && a.screenOn() {
			m.Lacks = append(m.Lacks, linuxNeedScreen)
		}
		m.judge()
		out[i] = m
	}
	return out, nil
}

type linuxQuery struct {
	Situation, Release, Need, Q string
	Page                        int
}

func parseLinuxQuery(v url.Values) linuxQuery {
	q := linuxQuery{Q: texto.Clip(strings.TrimSpace(v.Get("q")), maxSearchLen), Release: texto.Clip(strings.TrimSpace(v.Get("sistema")), 80), Page: 1}
	if _, i := findSituation(linuxSituations, v.Get("situacao")); i >= 0 {
		q.Situation = v.Get("situacao")
	}
	if _, ok := linuxNeedOf(v.Get("falta")); ok {
		q.Need = v.Get("falta")
	}
	if n, _ := strconv.Atoi(v.Get("pagina")); n > 1 {
		q.Page = n
	}
	return q
}

func (q linuxQuery) href(path string) string {
	v := url.Values{}
	for k, s := range map[string]string{"situacao": q.Situation, "sistema": q.Release, "falta": q.Need, "q": q.Q} {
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

// text: o filtro em palavras.
func (q linuxQuery) text() string {
	var parts []string
	if s, i := findSituation(linuxSituations, q.Situation); i >= 0 {
		parts = append(parts, strings.ToLower(s.Label))
	}
	if q.Release != "" {
		parts = append(parts, q.Release)
	}
	if n, ok := linuxNeedOf(q.Need); ok {
		parts = append(parts, "falta: "+n.Short)
	}
	if q.Q != "" {
		parts = append(parts, "“"+q.Q+"”")
	}
	return strings.Join(parts, " · ")
}

// filter: as linhas do filtro, quem mais precisa de alguém primeiro.
func (q linuxQuery) filter(all []linuxRow) []linuxRow {
	needle := foldText(q.Q)
	out := []linuxRow{}
	for _, m := range all {
		if q.Situation != "" && m.Situation != q.Situation || q.Release != "" && m.Release != q.Release || q.Need != "" && !slices.Contains(m.Lacks, q.Need) {
			continue
		}
		if needle != "" && !slices.ContainsFunc(append(m.E.texts("todos"), m.desk()), func(s string) bool { return strings.Contains(foldText(s), needle) }) {
			continue
		}
		out = append(out, m)
	}
	slices.SortStableFunc(out, func(a, b linuxRow) int {
		_, i := findSituation(linuxSituations, a.Situation)
		_, j := findSituation(linuxSituations, b.Situation)
		return cmp.Or(cmp.Compare(i, j), cmp.Compare(strings.ToLower(a.E.Name), strings.ToLower(b.E.Name)))
	})
	return out
}

// desk: "base Ubuntu 24.04 · GNOME · Wayland · exemplo.local".
func (m linuxRow) desk() string {
	if m.State == nil {
		return ""
	}
	base := linuxlife.BaseLabel(m.State)
	if base != "" {
		base = "base " + base
	}
	var parts []string
	for _, p := range []string{base, linuxDesktop(m.State), m.State.Domain} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, " · ")
}

// linuxDesktop: a área de trabalho e o que desenha a tela agora.
func linuxDesktop(s *protocol.LinuxState) string {
	text := s.Desktop
	if d := map[string]string{protocol.LinuxX11: "X11", protocol.LinuxWayland: "Wayland"}[s.Display]; d != "" {
		text = strings.TrimPrefix(text+" · "+d, " · ")
	}
	return text
}

type linuxReleaseRow struct {
	Name, Href, Text, Pill string
	N                      int
	Active                 bool
	end                    time.Time
	kind                   linuxlife.Kind
}

// linuxLifePill: como a situação do suporte aparece.
func linuxLifePill(k linuxlife.Kind) (class, label string) {
	switch k {
	case linuxlife.Ended:
		return "grave", "Acabou"
	case linuxlife.Ending:
		return "atencao", "Acaba em breve"
	case linuxlife.Extended:
		return "atencao", "Prazo estendido"
	case linuxlife.Current:
		return "ok", "Com suporte"
	case linuxlife.Rolling:
		return "sem_dado", "Contínua"
	}
	return "sem_dado", "Não se sabe"
}

type linuxListRow struct {
	ID, Name, Model, Local, User, System, Desk, Seen string
	Situation                                        macSituation
	Text, Life, Lacks, Tab                           string
}

type linuxNeedRow struct {
	linuxNeed
	N      int
	Filter string
	Active bool
}

type linuxView struct {
	pageBase
	Total      int
	KPIs       []macKPI
	Releases   []linuxReleaseRow
	Needs      []linuxNeedRow
	Stuck      int // com o agente anterior e o SELinux: não se atualizam sozinhos
	Ready      int
	Rows       []linuxListRow
	Found      int
	Range      string
	Prev, Next string
	Q          linuxQuery
	Filter     string
	CSV        string
	Programs   int
	CanJob     bool
	Support    linuxSupportView
	Flash      string
	FlashBad   bool
}

func (m linuxRow) row() linuxListRow {
	s, _ := findSituation(linuxSituations, m.Situation)
	r := linuxListRow{ID: m.E.ID, Name: cmp.Or(m.E.Name, short(m.E.ID)), Model: m.E.Model, Local: m.E.localText(), System: cmp.Or(m.E.OS, "—"), Desk: m.desk(), Seen: ago(m.Silent),
		Situation: s, Text: m.Text}
	if len(m.E.Users) > 0 {
		r.User = cmp.Or(m.E.Users[0].DisplayName, m.E.Users[0].Account)
	}
	if m.Life.Bad() && m.Situation != linuxEnded {
		r.Life = texto.Capital(m.Life.Text) + "."
	}
	var lacks []string
	for _, id := range m.Lacks {
		n, _ := linuxNeedOf(id)
		lacks = append(lacks, n.Short)
	}
	r.Lacks = strings.Join(lacks, ", ")
	switch {
	case linuxTrouble(m.State) != "":
		r.Tab = "?aba=diagnostico#correcoes"
	case m.Situation == linuxUpdate || m.Situation == linuxToAllow || m.Situation == linuxNeedsIT || m.Situation == linuxReboot:
		r.Tab = "?aba=pendencias"
	}
	return r
}

// linuxReleases junta por versão: a que acabou primeiro, no alto.
func linuxReleases(all []linuxRow, active string) []linuxReleaseRow {
	by := map[string]*linuxReleaseRow{}
	for _, m := range all {
		r := by[m.Release]
		if r == nil {
			r = &linuxReleaseRow{Name: m.Release, Href: linuxQuery{Release: m.Release}.href(linuxPath) + "#lista", Active: active == m.Release, end: m.Life.End, kind: m.Life.Kind, Text: m.Life.Text}
			by[m.Release] = r
		}
		// Dois computadores da mesma versão podem ter prazos diferentes (o Ubuntu Pro ligado num só): vale o que acaba antes.
		if m.Life.Kind == linuxlife.Ended || !m.Life.End.IsZero() && (r.end.IsZero() || m.Life.End.Before(r.end)) { // o agente anterior pode não saber dizer
			r.end, r.kind, r.Text = m.Life.End, m.Life.Kind, m.Life.Text
		}
		r.N++
	}
	out := make([]linuxReleaseRow, 0, len(by))
	for _, r := range by {
		r.Pill, _ = linuxLifePill(r.kind)
		out = append(out, *r)
	}
	slices.SortFunc(out, func(a, b linuxReleaseRow) int {
		return cmp.Or(cmp.Compare(btoi(a.end.IsZero()), btoi(b.end.IsZero())), a.end.Compare(b.end), strings.Compare(a.Name, b.Name))
	})
	return out
}

func (r linuxReleaseRow) Label() string { _, l := linuxLifePill(r.kind); return l }

// selinuxByDefault: a família em que o SELinux vem ligado. Nela, o agente anterior a 24/12/2026 baixa a versão nova e não consegue se trocar (docs/linux.md).
func selinuxByDefault(release string) bool {
	low := strings.ToLower(release)
	return slices.ContainsFunc([]string{"red hat", "rocky", "almalinux", "oracle linux", "centos", "fedora"}, func(p string) bool { return strings.HasPrefix(low, p) })
}

// linuxPage: GET /painel/linux.
func (a *api) linuxPage(w http.ResponseWriter, r *http.Request) {
	v := linuxView{pageBase: a.base(r, "Linux", "linux"), Q: parseLinuxQuery(r.URL.Query())}
	all, err := a.fleetLinux(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os computadores com Linux", err)
		return
	}
	v.Total, v.Programs, v.CanJob = len(all), len(a.linuxApps()), v.Admin && a.jobKey != nil
	per, needs := map[string]int{}, map[string]int{}
	for _, m := range all {
		per[m.Situation]++
		for _, id := range m.Lacks {
			needs[id]++
		}
		if len(m.Lacks) == 0 {
			v.Ready++
		}
		if slices.Contains(m.Lacks, linuxNeedAgent) && selinuxByDefault(m.Release) {
			v.Stuck++
		}
	}
	for _, s := range linuxSituations {
		v.KPIs = append(v.KPIs, macKPI{Label: s.Label, Sub: s.Sub, Class: s.Color, N: per[s.ID], Href: linuxQuery{Situation: s.ID}.href(linuxPath) + "#lista", Active: v.Q.Situation == s.ID})
	}
	for _, n := range linuxNeeds {
		if needs[n.ID] > 0 || v.Q.Need == n.ID {
			v.Needs = append(v.Needs, linuxNeedRow{linuxNeed: n, N: needs[n.ID], Filter: linuxQuery{Need: n.ID}.href(linuxPath) + "#lista", Active: v.Q.Need == n.ID})
		}
	}
	v.Releases = linuxReleases(all, v.Q.Release)
	found := v.Q.filter(all)
	v.Found = len(found)
	pages := max(1, (len(found)+linuxPerPage-1)/linuxPerPage)
	v.Q.Page = min(v.Q.Page, pages)
	from, to := (v.Q.Page-1)*linuxPerPage, min(v.Q.Page*linuxPerPage, len(found))
	for _, m := range found[from:to] {
		v.Rows = append(v.Rows, m.row())
	}
	if len(found) > 0 {
		v.Range = fmt.Sprintf("%d–%d de %d", from+1, to, len(found))
	}
	link := func(p int) string { q := v.Q; q.Page = p; return q.href(linuxPath) }
	if v.Q.Page > 1 {
		v.Prev = link(v.Q.Page - 1)
	}
	if v.Q.Page < pages {
		v.Next = link(v.Q.Page + 1)
	}
	v.CSV = linuxQuery{Situation: v.Q.Situation, Release: v.Q.Release, Need: v.Q.Need, Q: v.Q.Q}.href(linuxPath + ".csv")
	v.Filter = v.Q.text()
	if v.Support, err = a.linuxSupportViewOf(r.Context(), v.Admin && len(all) > 0, func(id string) string {
		if i := slices.IndexFunc(all, func(m linuxRow) bool { return m.E.ID == id }); i >= 0 {
			return cmp.Or(all[i].E.Name, short(id))
		}
		return short(id)
	}); err != nil {
		a.internalError(w, r, "ler a conta de suporte dos computadores com Linux", err)
		return
	}
	v.Flash, v.FlashBad = linuxSupportFlash(r.URL.Query())
	a.render(w, r, http.StatusOK, "linux", v)
}

// linuxCSV: GET /painel/linux.csv, com o mesmo filtro.
func (a *api) linuxCSV(w http.ResponseWriter, r *http.Request) {
	all, err := a.fleetLinux(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "ler os computadores com Linux", err)
		return
	}
	header := []string{"id", "computador", "modelo", "local", "usuario", "sistema", "suporte", "suporte_ate", "situacao", "detalhe", "correcoes_aprovadas", "correcoes_a_aprovar", "com_exploracao_conhecida",
		"reinicio_pendente", "area_de_trabalho", "dominio", "falta_para_cuidar_de_longe", "visto_em_utc", "base"}
	found := parseLinuxQuery(r.URL.Query()).filter(all)
	data := make([][]string, 0, len(found))
	for _, m := range found {
		l := m.row()
		_, life := linuxLifePill(m.Life.Kind)
		end, desktop, domain, reboot := "", "", "", "não"
		if !m.Life.End.IsZero() {
			end = m.Life.End.Format(time.DateOnly)
		}
		if m.State != nil {
			desktop, domain = linuxDesktop(m.State), m.State.Domain
		}
		if m.Reboot {
			reboot = "sim"
		}
		data = append(data, []string{l.ID, l.Name, l.Model, l.Local, l.User, l.System, life, end, l.Situation.Label, l.Text, strconv.Itoa(m.Approved), strconv.Itoa(m.Waiting), strconv.Itoa(m.Exploited),
			reboot, desktop, domain, l.Lacks, export.When(m.E.LastSeen), linuxlife.BaseLabel(m.State)})
	}
	a.sendCSV(w, r, "patchd-linux-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

// linuxParams: o que o agente diz do Linux, no quadro do sistema da página do computador.
func linuxParams(o protocol.OSInfo, s *protocol.LinuxState, now time.Time) []paramRow {
	if o.Family != "linux" {
		return nil
	}
	out := []paramRow{{Label: "Suporte da distribuição", Value: texto.Capital(linuxlife.Of(o.Name, o.Version, s, now).Text)}}
	if s == nil {
		return out
	}
	if base := linuxlife.BaseLabel(s); base != "" {
		out = append(out, paramRow{Label: "Base", Value: base})
	}
	if s.Pro != nil {
		out = append(out, paramRow{Label: "Ubuntu Pro", Value: map[bool]string{true: "ligado", false: "desligado"}[*s.Pro]})
	}
	out = append(out, paramRow{Label: "Área de trabalho", Value: cmp.Or(linuxDesktop(s), "nenhuma: é um servidor")})
	if s.Domain != "" {
		out = append(out, paramRow{Label: "Domínio", Value: s.Domain + " (" + map[string]string{"sssd": "pelo SSSD", "winbind": "pelo Winbind"}[s.DomainBy] + ")"})
	}
	if s.CanTell != nil && !*s.CanTell {
		out = append(out, paramRow{Label: "Avisos na tela", Value: "não aparecem: falta o zenity (instale pela aba Software)"})
	}
	return out
}

func init() {
	template.Must(pages.New("linux").Parse(`{{template "topo" .}}
<h1>{{.Title}}</h1>
<p class="muted">Cada computador com Linux, o que ele precisa e por quê.</p>
{{if .Flash}}<p class="aviso {{if .FlashBad}}erro{{else}}ok{{end}}" role="status">{{.Flash}}</p>{{end}}
{{if .Total}}<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
<div class="card" id="versoes"><div class="card-cab"><h2>Até quando cada versão recebe correções</h2><span class="muted">{{.Total}} {{if eq .Total 1}}computador{{else}}computadores{{end}}</span></div><div class="tabela"><table><thead><tr><th>Sistema</th><th>Computadores</th><th>Suporte</th></tr></thead><tbody>
{{range .Releases}}<tr{{if .Active}} class="seg-ativo"{{end}}><td class="nowrap"><a href="{{.Href}}">{{.Name}}</a></td><td class="num">{{.N}}</td><td><span class="nivel-pill {{.Pill}}">{{.Label}}</span> {{.Text}}</td></tr>{{end}}</tbody></table></div></div>
<div class="card" id="cuidar-de-longe"><div class="card-cab"><h2>Cuidar de longe</h2><span class="muted">{{.Ready}} de {{.Total}} {{if eq .Total 1}}computador pronto{{else}}computadores prontos{{end}}</span></div>{{if .Needs}}<div class="tabela"><table><thead><tr><th>O que falta</th><th>Computadores</th><th>Sem isso</th></tr></thead><tbody>
{{range .Needs}}<tr{{if .Active}} class="seg-ativo"{{end}}><td>{{if .N}}<a href="{{.Filter}}">{{.Lack}}</a>{{else}}{{.Lack}}{{end}}</td><td class="num {{if .N}}v-laranja{{else}}v-zero{{end}}">{{.N}}</td><td>{{.Why}}{{if and .Href .N $.CanJob}} <a class="btn" href="{{.Href}}">{{.Action}}</a>{{end}}</td></tr>{{end}}</tbody></table></div>
{{if .Stuck}}<p><strong>{{if eq .Stuck 1}}Um deles não se atualiza sozinho{{else}}{{.Stuck}} deles não se atualizam sozinhos{{end}}.</strong> No RHEL, no Rocky, no Alma e no Fedora, com o SELinux ligado, o agente anterior baixa a versão nova e não consegue se trocar. Rode isto uma vez em cada um, no terminal da página dele ou por um pacote de scripts, e publique a versão nova: ele se troca no contato seguinte, em até uma hora. Daí em diante, vai sozinho.</p><pre class="comando">d=/var/lib/patchd/update; mkdir -p -m 700 $d &amp;&amp; chcon -t bin_t $d &amp;&amp; rm -f $d/attempt.json</pre>{{end}}
{{else}}<p class="muted">Nada falta em nenhum: a TI cuida de todos sem ir até eles.</p>{{end}}</div>
{{template "conta-de-suporte-linux" .Support}}
<div class="card" id="programas"><div class="card-cab"><h2>Programas</h2><a class="btn" href="/painel/linux/programas">Abrir a lista</a></div><p class="muted">{{.Programs}} programas prontos para instalar com um clique, na aba Software de cada computador, por campanha ou pela Central.</p></div>
<div class="card" id="lista"><div class="card-cab"><h2>Computadores{{if .Filter}} · {{.Filter}}{{end}} <span class="muted">({{.Found}})</span></h2><span class="grupo-btn">{{if .Filter}}<a class="btn" href="/painel/linux">Limpar filtro</a>{{end}}<a class="btn" href="{{.CSV}}">CSV</a></span></div>
<form class="seg-busca" method="get" action="/painel/linux">{{if .Q.Situation}}<input type="hidden" name="situacao" value="{{.Q.Situation}}">{{end}}{{if .Q.Release}}<input type="hidden" name="sistema" value="{{.Q.Release}}">{{end}}{{if .Q.Need}}<input type="hidden" name="falta" value="{{.Q.Need}}">{{end}}<input type="search" name="q" value="{{.Q.Q}}" maxlength="100" placeholder="nome, usuário, serial, modelo, local, área de trabalho" aria-label="buscar na lista"><button type="submit">Buscar</button></form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Pessoa</th><th>Sistema</th><th>Situação</th><th>Contato</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.ID}}{{.Tab}}">{{.Name}}</a>{{if .Model}}<br><small class="muted">{{.Model}}</small>{{end}}</td>
<td>{{if .User}}{{.User}}{{else}}—{{end}}{{if .Local}}<br><small class="muted">{{.Local}}</small>{{end}}</td>
<td>{{.System}}{{if .Desk}}<br><small class="muted">{{.Desk}}</small>{{end}}</td>
<td class="mac-sit"><span class="nivel-pill {{.Situation.Pill}}">{{.Situation.Label}}</span> {{.Text}}{{if .Life}}<br><small class="muted">{{.Life}}</small>{{end}}{{if .Lacks}}<br><small class="muted">Para cuidar de longe, falta: {{.Lacks}}</small>{{end}}</td><td class="nowrap">{{.Seen}}</td></tr>{{end}}</tbody></table></div>
<p class="paginas"><span class="muted">{{.Range}}</span>{{if .Prev}} <a class="btn sec" href="{{.Prev}}#lista">Anterior</a>{{end}}{{if .Next}} <a class="btn sec" href="{{.Next}}#lista">Próxima</a>{{end}}</p>
{{else}}<p class="vazio"><strong>Nenhum computador aqui</strong>Nada no filtro escolhido.</p>{{end}}</div>
{{else}}<p class="vazio"><strong>Nenhum Linux no parque</strong>Quando um computador com Linux e o agente fizer o primeiro contato, ele aparece aqui.</p>{{end}}
{{template "fim" .}}`))
}
