package api

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/devclass"
	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Inventário › Sem o agente (docs/cobertura.md): quem não tem o agente e quem perdeu contato, pelo que a Trend, os vizinhos, a Descoberta e os registros
// recusados já viram, e por uma lista do AD, do ITSM ou do patrimônio.

const (
	coveragePath  = "/painel/inventario/sem-agente"
	coverageBody  = coverage.MaxBytes + 1<<20
	coverageRows  = 100 // as linhas de cada página de um quadro; o CSV leva todas
	coverageFirst = 20  // e as de cada quadro na visão geral, com o caminho para o resto
	// listLooksWrong: com menos que isso da lista no patchd, em cem, ela deve ter vindo com a coluna errada.
	listLooksWrong = 5
)

// As situações, no filtro e no CSV.
const (
	covStalled = "parados"
	covMissing = "faltam"
	covQuiet   = "silencio"
	covUnused  = "fora-de-uso"
	covExtra   = "fora-da-lista"
	covExempt  = "dispensados"
	covCentral = "sem-central"
	// covRecovery: onde o agente parou, e como voltou (recovery.go).
	covRecovery = "recuperacao"
)

// coverageKeep: por quanto tempo a conferência serve aos números da página inicial, do robô e da página do computador.
const coverageKeep = 5 * time.Minute

// coverageState é o parque conferido, com o que serviu para conferi-lo.
type coverageState struct {
	coverage.Report
	List    store.CoverageList
	HasList bool
	Exempt  []store.CoverageExemption
	Central []store.CentralGone // com o agente, e sem o arquivo da Central
	// Recovery: as vezes em que o agente parou, no último mês.
	Recovery []store.Recovery
}

type coverageCache struct {
	mu sync.Mutex
	st coverageState
	at time.Time
}

// trendSightings: os computadores que a Trend conhece, e quando falou com cada um.
func (a *api) trendSightings(ctx context.Context) (out []coverage.Sighting, err error) {
	var eps []visionone.EndpointRow
	if db, ok := a.store.(interface {
		VisionOneEndpoints(ctx context.Context) ([]visionone.EndpointRow, error)
	}); ok { // só o PostgreSQL os guarda
		if eps, err = db.VisionOneEndpoints(ctx); err != nil {
			return nil, fmt.Errorf("endpoints da Trend: %w", err)
		}
	}
	for _, e := range eps {
		at := latestOf(e.EPPLastConnected, e.EDRLastConnected)
		if at.IsZero() {
			continue
		}
		out = append(out, coverage.Sighting{Source: coverage.SourceTrend, Name: e.Name, IP: visionone.IdentifyingIP(e.IPs), MachineID: e.MachineID, Weak: e.Via == visionone.ViaIP,
			System: e.OSName, At: at})
	}
	return out, nil
}

// neighborSighting: o vizinho, como a conferência o vê.
func neighborSighting(n protocol.Neighbor, dev deviceInfo) coverage.Sighting {
	s := coverage.Sighting{Source: coverage.SourceNeighbor, IP: n.IP, MAC: n.MAC, At: n.SeenAt, Other: !isComputer(dev.Kind)}
	said := ""
	if n.Detail != nil {
		said = n.Detail.NetBIOS
	}
	s.Name, s.FromDNS = coverage.NeighborName(n.Name, said)
	if !s.Other {
		s.System = dev.KindLabel
	}
	return s
}

// scanSighting: o que a varredura do servidor achou no endereço. O nome é o do DNS reverso.
func scanSighting(ip, name string, at time.Time) coverage.Sighting {
	return coverage.Sighting{Source: coverage.SourceScan, Name: name, FromDNS: true, IP: ip, At: at}
}

// fleet: para a Descoberta saber de quem é um endereço, com as mesmas regras da página Sem o agente.
func (a *api) fleet(ctx context.Context) (*coverage.Fleet, error) {
	rows, err := a.store.InventoryList(ctx)
	if err != nil {
		return nil, err
	}
	trend, err := a.trendSightings(ctx)
	if err != nil {
		return nil, err
	}
	return coverage.NewFleet(coverageMachines(rows), trend), nil
}

// sightings: os computadores que as outras fontes viram.
func (a *api) sightings(ctx context.Context) ([]coverage.Sighting, error) {
	out, err := a.trendSightings(ctx)
	if err != nil {
		return nil, err
	}
	labels, err := a.store.DeviceLabels(ctx)
	if err != nil {
		return nil, fmt.Errorf("etiquetas da rede: %w", err)
	}
	reports, err := a.store.NeighborReports(ctx)
	if err != nil {
		return nil, fmt.Errorf("vizinhos: %w", err)
	}
	var names map[string]string
	if len(reports) > 0 {
		if names, err = a.machineNames(ctx); err != nil {
			return nil, err
		}
	}
	for id, list := range reports {
		for _, n := range list {
			if n.Check() != nil {
				continue
			}
			s := neighborSighting(n, classify(neighborInput(n), n.IP, labels))
			s.By = cmp.Or(names[id], short(id))
			out = append(out, s)
		}
	}
	hosts, err := a.store.DiscoveryHosts(ctx)
	if err != nil {
		return nil, fmt.Errorf("varredura da rede: %w", err)
	}
	for _, h := range hosts {
		dev := classify(devclass.Input{Name: h.Hostname, Ports: parsePorts(h.Ports)}, h.IP, labels)
		s := scanSighting(h.IP, h.Hostname, h.LastSeenAt)
		if s.Other = !isComputer(dev.Kind); !s.Other {
			s.System = dev.KindLabel
		}
		out = append(out, s)
	}
	refused, err := a.store.RefusedEnrollments(ctx)
	if err != nil {
		return nil, fmt.Errorf("registros recusados: %w", err)
	}
	for _, r := range refused {
		out = append(out, coverage.Sighting{Source: coverage.SourceEnroll, Name: r.Hostname, IP: r.Address, System: refusedSystem(r.OSFamily), By: refusedWhy(r.Reason), At: r.LastAt})
	}
	return out, nil
}

func isComputer(k devclass.Kind) bool {
	return k == devclass.Windows || k == devclass.Linux || k == devclass.Mac || k == devclass.Computer
}

func latestOf(list ...*time.Time) (at time.Time) {
	for _, t := range list {
		if t != nil && t.After(at) {
			at = *t
		}
	}
	return at.UTC()
}

// coverageMachines: os computadores que têm o agente, com o que serve para reconhecê-los.
func coverageMachines(rows []store.InventoryRow) []coverage.Machine {
	out := make([]coverage.Machine, 0, len(rows))
	for _, r := range rows {
		m := coverage.Machine{ID: r.ID, Name: r.Hostname, Serial: r.Serial, System: r.OSName, IP: r.CheckinAddr, LastSeen: r.LastSeenAt}
		if r.CheckinAddr != "" {
			m.IPs = append(m.IPs, r.CheckinAddr)
		}
		if r.State != nil {
			for _, n := range r.State.Interfaces {
				if n.MAC != "" && !n.LocalMAC {
					m.MACs = append(m.MACs, n.MAC)
				}
				for _, s := range append(slices.Clone(n.IPv4), n.IPv6...) {
					if p, err := netip.ParsePrefix(s); err == nil {
						m.IPs = append(m.IPs, visionone.IdentifyingIP([]string{p.Addr().String()}))
					}
				}
			}
		}
		out = append(out, m)
	}
	return out
}

// coverageNow confere o parque de agora.
func (a *api) coverageNow(ctx context.Context) (st coverageState, err error) {
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return st, err
	}
	seen, err := a.sightings(ctx)
	if err != nil {
		return st, err
	}
	if st.List, st.HasList, err = a.store.CoverageList(ctx); err != nil {
		return st, fmt.Errorf("lista de conferência: %w", err)
	}
	if st.Exempt, err = a.store.CoverageExemptions(ctx); err != nil {
		return st, fmt.Errorf("dispensados do agente: %w", err)
	}
	if st.Central, err = a.store.CentralsGone(ctx); err != nil {
		return st, fmt.Errorf("computadores sem a Central: %w", err)
	}
	if st.Recovery, err = a.store.Recoveries(ctx, store.RecoveryFilter{Since: a.now().AddDate(0, 0, -recoveryDays)}); err != nil {
		return st, fmt.Errorf("recuperações do agente: %w", err)
	}
	names := make([]string, len(st.Exempt))
	for i, e := range st.Exempt {
		names[i] = e.Name
	}
	st.Report = coverage.Build(coverage.Input{Now: a.now(), Machines: coverageMachines(rows), Sightings: seen, Items: st.List.Items, Exempt: names})
	return st, nil
}

// coverageLately é a conferência de há pouco, para quem a pede a toda hora. Como a lista do Inventário, só guarda quando o servidor liga a cópia.
func (a *api) coverageLately(ctx context.Context) (coverageState, error) {
	if a.invList.ttl <= 0 {
		return a.coverageNow(ctx)
	}
	c := &a.covCache
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := a.now(); !c.at.IsZero() && !now.Before(c.at) && now.Sub(c.at) < coverageKeep {
		return c.st, nil
	}
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second) // a leitura serve a todos os que esperam
	defer cancel()
	st, err := a.coverageNow(qctx)
	if err == nil {
		c.st, c.at = st, a.now()
	}
	return st, err
}

func (a *api) coverageChanged() {
	a.covCache.mu.Lock()
	a.covCache.st, a.covCache.at = coverageState{}, time.Time{}
	a.covCache.mu.Unlock()
}

// stalledNote mostra o último indício e o que conferir. Outra fonte não comprova o estado do serviço.
func (a *api) stalledNote(ctx context.Context, id string, lastSeen time.Time) (string, error) {
	if a.now().Sub(lastSeen) < coverage.StalledAfter {
		return "", nil
	}
	st, err := a.coverageLately(ctx)
	if err != nil {
		return "", err
	}
	i := slices.IndexFunc(st.Stalled, func(s coverage.Stalled) bool { return s.ID == id })
	if i < 0 {
		return "", nil
	}
	group, signal := stalledTriage(st.Stalled[i].Signs)
	return "Agente sem contato há pelo menos 24 h. Depois, " + signText(signal, a.now()) + ". " + group.Advice, nil
}

// coverageSignals: na página inicial, o agente sem contato e, para quem administra, quem não o tem.
func (a *api) coverageSignals(ctx context.Context, admin bool) (out []dashboardSignal, err error) {
	st, err := a.coverageLately(ctx)
	if err != nil {
		return nil, err
	}
	if n := len(st.Stalled); n > 0 {
		out = append(out, dashboardSignal{Label: "Agente sem contato", Detail: "Sem resposta há pelo menos 24 h. Outra fonte detectou atividade depois do último contato.", N: n, Href: coveragePath + "?ver=" + covStalled, Color: "atencao"})
	}
	if _, n, _ := a.recoveryRows(st.Recovery, a.now()); n > 0 {
		out = append(out, dashboardSignal{Label: "O agente para e precisa de alguém", Detail: "A recuperação tentou e não conseguiu, ou ele para a toda hora.", N: n, Href: coveragePath + "?ver=" + covRecovery + "#recuperacao", Color: "erro"})
	}
	if n := len(st.Central); n > 0 {
		out = append(out, dashboardSignal{Label: "A Central sumiu do computador", Detail: "Em geral foi o antivírus, com um alarme falso.", N: n, Href: coveragePath + "?ver=" + covCentral, Color: "erro"})
	}
	if n := st.Absent(); n > 0 && admin {
		out = append(out, dashboardSignal{Label: "Computadores sem o agente", Detail: "Vistos pela Trend ou na rede no último mês, ou na lista de conferência.", N: n, Href: coveragePath + "?ver=" + covMissing, Color: "atencao"})
	}
	return out, nil
}

// signText: quem viu o computador, e quando.
func signText(s coverage.Sighting, now time.Time) string {
	when := ago(now.Sub(s.At))
	switch s.Source {
	case coverage.SourceTrend:
		return "a Trend falou com ele " + when
	case coverage.SourceNeighbor:
		return s.By + " o viu na rede " + when
	case coverage.SourceScan:
		return "a Descoberta o achou na rede " + when
	case coverage.SourceEnroll:
		return "tentou se registrar " + when + " (" + s.By + ")"
	}
	return when
}

type stalledGroup struct {
	Key, Label, Advice string
}

var (
	stalledEnroll  = stalledGroup{"registro", "Registro recusado", "Confira o motivo da recusa antes de renovar o token."}
	stalledNetwork = stalledGroup{"rede", "Visto na rede", "Confira o serviço e a conexão com o servidor. Se faltar o agente, verifique a quarentena antes de reinstalar."}
	stalledTrend   = stalledGroup{"trend", "Só na Trend", "A Trend também funciona fora da rede. Confira o acesso ao servidor ou ao relé."}
	stalledGroups  = []stalledGroup{stalledEnroll, stalledNetwork, stalledTrend}
)

// Uma única fila por computador no robô, na tela e no CSV. A recusa é a pista mais específica.
func stalledTriage(signs []coverage.Sighting) (stalledGroup, coverage.Sighting) {
	// Os sinais já vêm por data decrescente. Mostre no /maquina o que justifica a orientação.
	for _, sign := range signs {
		if sign.Source == coverage.SourceEnroll {
			return stalledEnroll, sign
		}
	}
	for _, sign := range signs {
		if sign.OnNetwork() {
			return stalledNetwork, sign
		}
	}
	return stalledTrend, signs[0] // coverage.Build só inclui computadores com pelo menos um sinal
}

func stalledFilter(q url.Values) string {
	if q.Get("ver") == covStalled {
		for _, g := range stalledGroups {
			if q.Get("sinal") == g.Key {
				return g.Key
			}
		}
	}
	return ""
}

// centralText: desde quando a Central falta e, se o agente tentou pô-la de volta, o que o Windows disse.
func centralText(c protocol.CentralGone, now time.Time) string {
	s := "sumiu " + ago(now.Sub(c.Since))
	if c.Reason != "" {
		s += "; o Windows não deixou pôr de volta: " + c.Reason
	}
	return s
}

// centralNote: o aviso na página do computador e no robô. Vazio: a Central está no lugar.
func centralNote(c *protocol.CentralGone, now time.Time) string {
	if c == nil {
		return ""
	}
	return "O arquivo da Central " + centralText(*c, now) + ". Em geral foi o antivírus, com um alarme falso: veja o que ele disse antes de pedir a exceção. O agente tenta pôr de volta uma vez por dia."
}

type coverageRow struct {
	Name, Href, System, IP, Seen, Link, LinkText, Used string
	Group                                              stalledGroup
	Exempt                                             string // o nome que o dispensa, ou pelo qual ele pode ser dispensado
	Signs                                              []string
}

type exemptRow struct {
	Name, Reason, By, At string
	N                    int
}

type coverageKPI struct {
	Label, Value, Sub, Href, Class string
	Active                         bool
}

type coverageView struct {
	pageBase
	Q, See                                 string
	Signal                                 string
	Groups                                 []stalledGroup
	GroupCounts                            map[string]int
	StalledFound                           int
	KPIs                                   []coverageKPI
	Stalled, Missing, Quiet, Unused, Extra []coverageRow
	NStalled, NMissing, NQuiet, NUnused    int
	NExtra, NExempt, Found                 int
	Exempted                               []coverageRow
	Exemptions                             []exemptRow
	Central                                []coverageRow
	NCentral                               int
	Recovery                               []recoveryRow
	NRecovery, RecoveryNeeds               int
	RecoveryOff                            bool
	MaxReason                              int
	List                                   *coverageListView
	NoSources                              bool // nenhuma fonte e nenhuma lista: não há com que conferir
	MaxMB                                  int
	Shown, Prev, Next                      string // as páginas do quadro escolhido
}

type coverageListView struct {
	At, By, Source, Columns                    string
	Total, With, Without, Unused, Extra, Offed int
	Wrong                                      bool
}

// coveragePage: GET /painel/inventario/sem-agente, para todos os perfis.
func (a *api) coveragePage(w http.ResponseWriter, r *http.Request) {
	a.renderCoverage(w, r, http.StatusOK, "")
}

func (a *api) renderCoverage(w http.ResponseWriter, r *http.Request, status int, problem string) {
	ctx, now := r.Context(), a.now()
	rep, err := a.coverageNow(ctx)
	if err != nil {
		a.internalError(w, r, "conferir o parque", err)
		return
	}
	q := r.URL.Query()
	v := coverageView{pageBase: a.base(r, "Sem o agente", "inventario"), Q: texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen), MaxMB: coverage.MaxBytes >> 20, MaxReason: maxExemptReason}
	v.Sub, v.Error = "sem-agente", problem
	if s := q.Get("ver"); slices.Contains([]string{covStalled, covMissing, covQuiet, covUnused, covExtra, covExempt, covCentral, covRecovery}, s) {
		v.See = s
	}
	switch q.Get("lista") {
	case "nova":
		v.Flash = "Lista conferida. Ela fica guardada: a página se refaz sozinha conforme os computadores entram."
	case "apagada":
		v.Flash = "Lista apagada."
	}
	if name, err := coverage.Pattern(q.Get("dispensado")); err == nil {
		v.Flash = name + " não conta mais como sem o agente."
	} else if name, err := coverage.Pattern(q.Get("volta")); err == nil {
		v.Flash = name + " voltou a contar."
	}
	rows := a.coverageRowsOf(rep, now, v.Admin)
	// cut: de onde até onde vão as linhas de um quadro. Sem filtro, só o começo de cada um; com ele, a página pedida.
	cut := func(n int) (from, to int) {
		if v.See == "" {
			return 0, min(n, coverageFirst)
		}
		page, pages := pageOf(q.Get("pagina"), n, coverageRows)
		from, to = (page-1)*coverageRows, min(page*coverageRows, n)
		at := func(page int) string {
			u := url.Values{"ver": {v.See}, "pagina": {strconv.Itoa(page)}}
			if v.Q != "" {
				u.Set("q", v.Q)
			}
			if v.Signal != "" {
				u.Set("sinal", v.Signal)
			}
			return coveragePath + "?" + u.Encode() + "#" + v.See
		}
		if pages > 1 {
			v.Shown = fmt.Sprintf("%d a %d de %d", from+1, to, n)
		}
		if page > 1 {
			v.Prev = at(page - 1)
		}
		if page < pages {
			v.Next = at(page + 1)
		}
		return from, to
	}
	v.Signal, v.Groups = stalledFilter(q), stalledGroups
	v.GroupCounts = make(map[string]int)
	for _, row := range rows[covStalled] {
		v.GroupCounts[row.Group.Key]++
	}
	unused := len(rows[covUnused])
	v.NCentral = len(rows[covCentral])
	v.NStalled, v.NMissing, v.NQuiet, v.NUnused, v.NExtra, v.NExempt = len(rep.Stalled), rep.Absent(), len(rep.Quiet), unused, len(rep.Extra), len(rows[covExempt])
	href := func(see string) string { return coveragePath + "?" + url.Values{"ver": {see}}.Encode() + "#" + see }
	pc := "—"
	if p := rep.Percent(); p >= 0 {
		pc = fmt.Sprintf("%d%%", p)
	}
	v.KPIs = []coverageKPI{
		{Label: "Cobertura", Value: pc, Sub: "dos computadores que se sabe em uso têm o agente funcionando", Href: coveragePath, Active: v.See == ""},
		{Label: "Com o agente funcionando", Value: fmt.Sprint(rep.Talking), Sub: "falaram nos últimos 7 dias", Href: "/painel/inventario", Class: "v-verde"},
		{Label: "Agente sem contato", Value: fmt.Sprint(v.NStalled), Sub: "há pelo menos 24 h, com atividade posterior", Href: coveragePath + "?ver=" + covStalled + "#filtros", Class: "v-laranja", Active: v.See == covStalled},
		{Label: "Sem o agente", Value: fmt.Sprint(v.NMissing), Sub: "vistos no último mês, ou na lista", Href: href(covMissing), Class: "v-vermelho", Active: v.See == covMissing},
		{Label: "Em silêncio", Value: fmt.Sprint(v.NQuiet), Sub: "há mais de 7 dias, e ninguém os viu ligados", Href: href(covQuiet), Class: "v-cinza", Active: v.See == covQuiet},
	}
	if v.NCentral > 0 {
		v.KPIs = append(v.KPIs, coverageKPI{Label: "Sem a Central", Value: fmt.Sprint(v.NCentral), Sub: "o arquivo sumiu; em geral foi o antivírus", Href: href(covCentral), Class: "v-vermelho", Active: v.See == covCentral})
	}
	recovered, needs, stopped := a.recoveryRows(rep.Recovery, now)
	if v.RecoveryNeeds, v.RecoveryOff = needs, a.noRecovery(); len(recovered) > 0 || v.See == covRecovery {
		class := "v-verde"
		if needs > 0 {
			class = "v-vermelho"
		}
		v.KPIs = append(v.KPIs, coverageKPI{Label: "Agente que parou", Value: fmt.Sprint(stopped), Sub: recoverySub(needs),
			Href: href(covRecovery), Class: class, Active: v.See == covRecovery})
	}
	if v.See == covRecovery || v.See == "" && needs > 0 {
		if v.See == "" {
			recovered = recovered[:needs] // sem filtro, só o que pede alguém
		}
		recovered = filterRecoveries(recovered, v.Q)
		v.NRecovery = len(recovered)
		v.Found += v.NRecovery
		from, to := cut(v.NRecovery)
		v.Recovery = recovered[from:to]
	}
	for _, x := range []struct {
		see string
		dst *[]coverageRow
	}{{covCentral, &v.Central}, {covStalled, &v.Stalled}, {covMissing, &v.Missing}, {covQuiet, &v.Quiet}, {covUnused, &v.Unused}, {covExtra, &v.Extra}, {covExempt, &v.Exempted}} {
		if v.See != "" && v.See != x.see || v.See == "" && !slices.Contains([]string{covCentral, covStalled, covMissing}, x.see) { // sem filtro, só o que pede alguém
			continue
		}
		found := filterCoverage(rows[x.see], v.Q, v.Signal)
		if x.see == covStalled {
			v.StalledFound = len(found)
		}
		v.Found += len(found)
		from, to := cut(len(found))
		*x.dst = found[from:to]
	}
	v.NoSources = !rep.HasList && len(rep.Missing) == 0 && len(rep.Stalled) == 0
	if v.See == covExempt {
		for _, e := range rep.Exempt {
			x := exemptRow{Name: e.Name, Reason: e.Reason, By: e.By, At: a.stamp(e.At)}
			for _, m := range rep.Missing {
				if m.Exempt == e.Name {
					x.N++
				}
			}
			v.Exemptions = append(v.Exemptions, x)
		}
	}
	if list := rep.List; rep.HasList {
		l := &coverageListView{At: a.stamp(list.At), By: list.By, Source: list.Source, Columns: list.Columns, Total: len(list.Items), With: rep.Listed, Unused: unused, Extra: len(rep.Extra), Offed: list.Disabled}
		for _, m := range rep.Missing {
			if m.Item != nil && m.Counts() {
				l.Without++
			}
		}
		l.Wrong = l.Total >= 10 && l.With*100 < l.Total*listLooksWrong
		v.List = l
	}
	a.render(w, r, status, "sem-agente", v)
}

// coverageRowsOf: as linhas de cada situação, como a tela as mostra.
func (a *api) coverageRowsOf(rep coverageState, now time.Time, admin bool) map[string][]coverageRow {
	out := map[string][]coverageRow{}
	for _, c := range rep.Central {
		out[covCentral] = append(out[covCentral], coverageRow{Name: cmp.Or(c.Hostname, short(c.MachineID)), Href: machinePath(c.MachineID), System: dash(c.AgentVersion), IP: "—",
			Seen: ago(now.Sub(c.LastSeenAt)), Signs: []string{centralText(c.CentralGone, now)}})
	}
	texts := func(l []coverage.Sighting) (s []string) {
		for _, x := range l {
			s = append(s, signText(x, now))
		}
		return s
	}
	machine := func(m coverage.Machine) coverageRow {
		return coverageRow{Name: cmp.Or(m.Name, short(m.ID)), Href: machinePath(m.ID), System: dash(m.System), IP: dash(m.IP), Seen: ago(now.Sub(m.LastSeen))}
	}
	for _, s := range rep.Stalled {
		r := machine(s.Machine)
		r.Signs = texts(s.Signs)
		r.Group, _ = stalledTriage(s.Signs)
		if admin && r.Group.Key == stalledEnroll.Key {
			r.Link, r.LinkText = agentTab+"#recusados", "Ver recusas"
		}
		out[covStalled] = append(out[covStalled], r)
	}
	for _, m := range rep.Quiet {
		out[covQuiet] = append(out[covQuiet], machine(m))
	}
	for _, m := range rep.Extra {
		out[covExtra] = append(out[covExtra], machine(m))
	}
	for _, m := range rep.Missing {
		r := coverageRow{Name: cmp.Or(m.Name, "(sem nome)"), System: dash(m.System), IP: dash(m.IP), Signs: texts(m.Signs)}
		if m.Item != nil && m.Item.LastUsed != nil {
			r.Used = m.Item.LastUsed.Format("02/01/2006")
		}
		if r.Exempt = m.Exempt; m.Exempt != "" {
			out[covExempt] = append(out[covExempt], r)
			continue
		}
		if m.Unused {
			out[covUnused] = append(out[covUnused], r)
			continue
		}
		if len(m.Signs) == 0 {
			r.Signs = []string{"só está na lista"}
			if r.Used != "" {
				r.Signs[0] += ", usado por último em " + r.Used
			}
		}
		if name, err := coverage.Pattern(m.Name); err == nil && admin && !strings.Contains(name, "*") {
			r.Exempt = name
		}
		switch {
		case !admin:
		case slices.ContainsFunc(m.Signs, func(s coverage.Sighting) bool { return s.Source == coverage.SourceEnroll }):
			r.Link, r.LinkText = agentTab+"#recusados", "Renovar o token"
		case m.NetworkIP() != "":
			r.Link, r.LinkText = "/painel/descoberta?"+url.Values{"q": {m.NetworkIP()}}.Encode()+"#resultados", "Instalar pela rede"
		}
		out[covMissing] = append(out[covMissing], r)
	}
	return out
}

func filterRecoveries(rows []recoveryRow, q string) []recoveryRow {
	if q = foldText(q); q == "" {
		return rows
	}
	return slices.DeleteFunc(slices.Clone(rows), func(x recoveryRow) bool {
		return !strings.Contains(foldText(x.Name+" "+x.Version+" "+x.What+" "+x.Why+" "+x.State), q)
	})
}

func filterCoverage(rows []coverageRow, q, signal string) []coverageRow {
	if q = foldText(q); q == "" && signal == "" {
		return rows
	}
	var out []coverageRow
	for _, r := range rows {
		if signal != "" && r.Group.Key != signal {
			continue
		}
		if q == "" || strings.Contains(foldText(strings.Join([]string{r.Name, r.System, r.IP, strings.Join(r.Signs, " ")}, "\x00")), q) {
			out = append(out, r)
		}
	}
	return out
}

// coverageCSV: GET /painel/inventario/sem-agente.csv, com o mesmo filtro. Sem ele, tudo.
func (a *api) coverageCSV(w http.ResponseWriter, r *http.Request) {
	rep, err := a.coverageNow(r.Context())
	if err != nil {
		a.internalError(w, r, "conferir o parque", err)
		return
	}
	now, q := a.now(), r.URL.Query()
	rows := a.coverageRowsOf(rep, now, false)
	see, search := q.Get("ver"), texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen)
	labels := []struct{ see, label string }{{covCentral, "com o agente, sem a Central"}, {covStalled, "agente sem contato"}, {covMissing, "sem o agente"}, {covQuiet, "em silêncio"}, {covUnused, "sem o agente, parece fora de uso"}, {covExempt, "sem o agente, dispensado"}, {covExtra, "com o agente, fora da lista"}}
	var out [][]string
	for _, l := range labels {
		if see != "" && see != l.see {
			continue
		}
		for _, x := range filterCoverage(rows[l.see], search, stalledFilter(q)) {
			out = append(out, []string{x.Name, l.label, strings.Trim(x.System, "—"), strings.Trim(x.IP, "—"), strings.Join(x.Signs, "; "), x.Seen, x.Used})
		}
	}
	if see == "" || see == covRecovery {
		l, _, _ := a.recoveryRows(rep.Recovery, now)
		for _, x := range filterRecoveries(l, search) {
			out = append(out, []string{x.Name, "o agente parou", "", "", strings.Trim(x.At+": "+x.What+". "+x.Why, ". ") + ". " + x.State, "", ""})
		}
	}
	a.sendCSV(w, r, "patchd-sem-agente-"+now.UTC().Format("20060102-1504")+".csv", len(out), func(b *bytes.Buffer) error {
		return export.Table(b, []string{"computador", "situacao", "sistema", "ip", "quem_viu", "ultimo_contato_do_agente", "ultimo_uso_na_lista"}, out)
	})
}

// coverageListAction: POST /painel/inventario/sem-agente/lista (multipart: arquivo ou texto), só admin.
func (a *api) coverageListAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	fail := func(why string) {
		a.renderCoverage(w, r, http.StatusUnprocessableEntity, "A lista não foi lida: "+why+".")
	}
	r.Body = http.MaxBytesReader(w, r.Body, coverageBody)
	if err := parseUpload(r, 1<<20); err != nil {
		if errors.As(err, new(*http.MaxBytesError)) {
			fail(fmt.Sprintf("o arquivo passa de %d MB", coverage.MaxBytes>>20))
			return
		}
		if errors.Is(err, errFormText) {
			fail(err.Error())
			return
		}
		fail("o formulário chegou pela metade")
		return
	}
	defer func() { _ = r.MultipartForm.RemoveAll() }()
	var in io.Reader = strings.NewReader(r.PostFormValue("texto"))
	source := ""
	if f, hdr, err := r.FormFile("arquivo"); err == nil {
		defer f.Close()
		in, source = f, texto.Clip(filepath.Base(strings.ReplaceAll(hdr.Filename, `\`, "/")), 200)
	}
	p, err := coverage.Parse(in, a.now())
	if err != nil {
		fail(err.Error())
		return
	}
	l := store.CoverageList{Items: p.Items, Source: source, Columns: strings.Join(p.Columns, ", "), Disabled: p.Disabled, By: s.Username, At: a.now().UTC()}
	if err := a.store.SaveCoverageList(r.Context(), l); err != nil {
		a.internalError(w, r, "guardar a lista", err)
		return
	}
	a.coverageChanged()
	a.audit(r, s, "cobertura.lista", source, fmt.Sprintf("%d computador(es) · %d linha(s) sem computador · %d repetida(s) · %d conta(s) desabilitada(s)", len(p.Items), p.Skipped, p.Duplicates, p.Disabled))
	http.Redirect(w, r, coveragePath+"?lista=nova", http.StatusSeeOther)
}

// coverageClearAction: POST /painel/inventario/sem-agente/lista/apagar, só admin.
func (a *api) coverageClearAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	had, err := a.store.DeleteCoverageList(r.Context())
	if err != nil {
		a.internalError(w, r, "apagar a lista", err)
		return
	}
	if had {
		a.coverageChanged()
		a.audit(r, s, "cobertura.lista_apagar", "", "")
	}
	http.Redirect(w, r, coveragePath+"?lista=apagada", http.StatusSeeOther)
}

const maxExemptReason = 100

// coverageExemptAction: POST /painel/inventario/sem-agente/dispensar (nome, motivo, volta), só admin: o computador não precisa do agente.
func (a *api) coverageExemptAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	name, err := coverage.Pattern(r.PostFormValue("nome"))
	if err != nil {
		a.renderCoverage(w, r, http.StatusUnprocessableEntity, "Nada foi dispensado: "+err.Error()+".")
		return
	}
	e := store.CoverageExemption{Name: name, Reason: texto.Clip(strings.Join(strings.Fields(texto.Clean(r.PostFormValue("motivo"))), " "), maxExemptReason), By: s.Username, At: a.now().UTC()}
	ok, err := a.store.SaveCoverageExemption(r.Context(), e)
	if err != nil {
		a.internalError(w, r, "dispensar do agente", err)
		return
	}
	if !ok {
		a.renderCoverage(w, r, http.StatusUnprocessableEntity, fmt.Sprintf("Nada foi dispensado: já há %d nomes. Use um * no lugar do que varia, como SRV-*.", store.MaxCoverageExemptions))
		return
	}
	a.coverageChanged()
	a.audit(r, s, "cobertura.dispensar", name, e.Reason)
	see := covMissing
	if r.PostFormValue("volta") == covExempt {
		see = covExempt
	}
	http.Redirect(w, r, coveragePath+"?"+url.Values{"ver": {see}, "dispensado": {name}}.Encode(), http.StatusSeeOther)
}

// coverageCountAction: POST /painel/inventario/sem-agente/contar (nome), só admin: o dispensado volta a contar.
func (a *api) coverageCountAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	r.Body = http.MaxBytesReader(w, r.Body, maxLoginBody)
	name := texto.Clip(r.PostFormValue("nome"), 64)
	had, err := a.store.DeleteCoverageExemption(r.Context(), name)
	if err != nil {
		a.internalError(w, r, "voltar a contar", err)
		return
	}
	if had {
		a.coverageChanged()
		a.audit(r, s, "cobertura.contar", name, "")
	}
	http.Redirect(w, r, coveragePath+"?"+url.Values{"ver": {covExempt}, "volta": {name}}.Encode(), http.StatusSeeOther)
}

var _ = template.Must(pages.New("sem-agente").Parse(`{{template "topo" .}}
<h1>Inventário <span class="muted">› Sem o agente</span></h1>
{{template "inventario-abas" "sem-agente"}}
<p class="muted">Compare os contatos do agente com a Trend, os vizinhos, a Descoberta, os registros recusados e a sua lista.</p>
<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if eq .Value "0"}}v-zero{{else}}{{.Class}}{{end}}">{{.Value}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
{{with .List}}<div class="card" id="lista"><div class="card-cab"><h2>A lista de conferência</h2><span class="muted">{{.At}}, por {{.By}}{{with .Source}} · <code>{{.}}</code>{{end}}</span></div>
<p><b>{{.Total}}</b> na lista: <b>{{.With}}</b> têm o agente, <a href="?ver=faltam#faltam"><b>{{.Without}}</b> não têm</a>{{if .Unused}} e <a href="?ver=fora-de-uso#fora-de-uso"><b>{{.Unused}}</b> parecem fora de uso</a>, sem ninguém entrar há mais de 90 dias{{end}}.{{if .Extra}} <a href="?ver=fora-da-lista#fora-da-lista"><b>{{.Extra}}</b> têm o agente e não estão nela</a>.{{end}}{{if .Offed}} <span class="muted">{{.Offed}} conta(s) desabilitada(s) ficaram de fora.</span>{{end}}{{with .Columns}} <span class="muted">Colunas usadas: {{.}}.</span>{{end}}</p>
{{if .Wrong}}<p class="aviso atencao">Quase nenhum computador da lista está no patchd. Confira se a coluna usada é mesmo a do computador.</p>{{end}}
{{if $.Admin}}<form class="inline" method="post" action="/painel/inventario/sem-agente/lista/apagar"><button class="perigo" type="submit">Apagar a lista</button></form>{{end}}</div>{{end}}
{{if .Admin}}<details class="card recolhido"{{if or .Error (and .NoSources (ne .See "recuperacao"))}} open{{end}}><summary>{{if .List}}Conferir com outra lista{{else}}Conferir com uma lista do AD, do ITSM ou do patrimônio{{end}}</summary>
<form class="formulario" method="post" action="/painel/inventario/sem-agente/lista" enctype="multipart/form-data">
<div class="campo"><label for="lista-texto">Cole os nomes, um por linha, ou as células copiadas do Excel, com o cabeçalho</label><textarea id="lista-texto" name="texto" rows="6" placeholder="EQ077001&#10;EQ077002"></textarea></div>
<div class="campo"><label for="lista-arquivo">ou envie o CSV, até {{.MaxMB}} MB</label><input id="lista-arquivo" type="file" name="arquivo" accept=".csv,.txt,text/csv,text/plain"><small class="muted">Servem as colunas Nome (ou Computador, Hostname, Name), Serial e Tombo; o último logon, se vier, separa o que parece fora de uso. O resto do arquivo não é guardado.</small></div>
<p class="acoes"><button type="submit">Conferir</button></p></form>
<details><summary>Como tirar a lista do AD</summary><p class="muted">Num computador com as ferramentas do AD (RSAT), no PowerShell. Só lê:</p>
<pre class="comando">Get-ADComputer -Filter 'Enabled -eq $true' -Properties OperatingSystem, LastLogonDate | Select-Object Name, OperatingSystem, LastLogonDate | Export-Csv computadores.csv -NoTypeInformation -Encoding UTF8</pre></details></details>{{end}}
{{if and .NoSources (ne .See "recuperacao")}}<p class="vazio"><strong>Nada a mostrar ainda.</strong> Ninguém viu um computador sem o agente. Para conferir de verdade, {{if .Admin}}cole acima a lista dos que existem, ou ligue os <a href="/painel/configuracao?aba=parametros">vizinhos na rede</a> e o Vision One{{else}}peça a quem administra que envie a lista dos que existem{{end}}.</p>{{end}}
<form id="filtros" class="busca" method="get" action="/painel/inventario/sem-agente">{{if .See}}<input type="hidden" name="ver" value="{{.See}}">{{end}}
{{if eq .See "parados"}}<select name="sinal" aria-label="Atividade após o último contato"><option value="">Todos os sinais ({{.NStalled}})</option>
{{range .Groups}}<option value="{{.Key}}"{{if eq $.Signal .Key}} selected{{end}}>{{.Label}} ({{index $.GroupCounts .Key}})</option>{{end}}</select>{{end}}
<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="nome, sistema, IP ou quem viu" aria-label="buscar"><button type="submit">Buscar</button>{{if or .Q .See}} <a class="btn" href="/painel/inventario/sem-agente">Limpar</a>{{end}} <button class="sec" type="submit" formaction="/painel/inventario/sem-agente.csv">CSV</button></form>{{if .Stalled}}<p class="muted">Só os sem contato, com tipo, modelo, prédio e sala: <a href="/painel/resumo/sem-contato{{with .Signal}}-{{.}}{{end}}/xlsx">Excel</a> ou <a href="/painel/resumo/sem-contato{{with .Signal}}-{{.}}{{end}}/csv">CSV</a>. As outras listas ficam em <a href="/painel/resumo">Resumo e planilhas</a>.</p>{{end}}
{{if or (eq .See "recuperacao") .Recovery}}<div class="card" id="recuperacao"><div class="card-cab"><h2>Agente que parou</h2><span class="muted">{{.NRecovery}}</span></div>
{{if .RecoveryOff}}<p class="aviso atencao">A recuperação automática está desligada em Configuração › Parâmetros: o agente que parar fica parado.</p>{{end}}
<p>Quando o agente é parado, desativado ou apagado, a recuperação do próprio computador o põe de volta em poucos minutos. Vêm primeiro os que ela não conseguiu e os que pararam 3 vezes ou mais em 7 dias.</p>
<details><summary>O que fazer quando ele não volta</summary><ol>
<li><b>O programa sumiu.</b> Em geral é o antivírus. Na console dele, veja a detecção e o SHA-256, e compare com o publicado. Se for igual, a exceção é da equipe de segurança; se for diferente, não é o nosso: isole o computador.</li>
<li><b>Para a toda hora.</b> Veja o motivo na linha: uma ferramenta de limpeza, ou alguém com administrador local. Se é de propósito, use <code>patchd-agent service pause 8h</code> no computador, e ele fica parado até lá.</li>
<li><b>A versão nova não ficou de pé.</b> Ele voltou para a anterior. Não publique essa versão para mais gente.</li>
<li><b>Não sobrou nada no computador.</b> Instale por cima, com o mesmo instalador: a identidade fica.</li></ol></details>
{{if .Recovery}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Quando</th><th>O que houve</th><th>Como está</th><th>Em 7 dias</th></tr></thead><tbody>{{range .Recovery}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a><br><small class="muted">{{.Version}}</small></td><td class="nowrap">{{.At}}</td><td class="col-texto">{{.What}}{{with .Why}}<br><small class="muted">{{.}}</small>{{end}}</td><td><span class="job {{.Class}}">{{.State}}</span></td><td>{{if .Times}}{{.Times}} vez(es){{else}}—{{end}}</td></tr>{{end}}</tbody></table></div>{{if gt .NRecovery (len .Recovery)}}{{if .See}}{{template "cobertura-paginas" .}}{{else}}<p><a href="?ver=recuperacao#recuperacao">Ver todos os {{.NRecovery}} →</a></p>{{end}}{{end}}
{{else}}<p class="muted">{{if .Q}}Nenhum com essa busca.{{else}}Nenhum agente parou nos últimos 30 dias.{{end}}</p>{{end}}</div>{{end}}
{{if or (eq .See "sem-central") (and (eq .See "") .Central)}}<div class="card" id="sem-central"><div class="card-cab"><h2>Com o agente, e sem a Central</h2><span class="muted">{{.NCentral}}</span></div>
<p>O agente pôs a Central no computador, e o arquivo sumiu. Só um administrador ou o antivírus conseguem apagá-lo. Se foram muitos de uma vez, logo depois de uma versão nova, é quase certo que seja um <b>alarme falso</b>: não publique para mais gente.</p>
<ol><li>Na console do antivírus, veja o nome da detecção e o SHA-256 do arquivo que ele segurou.</li><li>Compare com o do <code>patchd-app.exe</code> publicado (no fim do <code>deploy/agente.sh</code>, ou em <code>dist/SHA256SUMS</code>). Se for diferente, não é o nosso: isole o computador, na aba Segurança dele, e trate como incidente.</li><li>Se for igual, a exceção é da equipe de segurança. Feita, o agente põe a Central de volta sozinho, em até um dia; para já, abra o instalador por cima.</li></ol>
{{if .Central}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Agente</th><th>O que houve</th><th>O agente falou</th></tr></thead><tbody>{{range .Central}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a></td><td>{{.System}}</td><td class="col-texto">{{range .Signs}}{{.}}{{end}}</td><td class="nowrap">{{.Seen}}</td></tr>{{end}}</tbody></table></div>{{if gt .NCentral (len .Central)}}{{if .See}}{{template "cobertura-paginas" .}}{{else}}<p><a href="?ver=sem-central#sem-central">Ver todos os {{.NCentral}} →</a></p>{{end}}{{end}}
{{else}}<p class="muted">Nenhum{{if .Q}} com essa busca{{end}}.</p>{{end}}</div>{{end}}
{{if or (eq .See "parados") (and (eq .See "") .Stalled)}}<div class="card" id="parados"><div class="card-cab"><h2>Agente sem contato</h2><span class="muted">{{.StalledFound}} de {{.NStalled}}</span></div>
<p>O agente não responde há pelo menos 24 h. Outra fonte registrou atividade depois do último contato. O serviço pode estar em execução.</p>
{{if not .See}}<p><a class="btn" href="?ver=parados#filtros">Filtrar por sinal e exportar</a></p>{{end}}
{{if .Stalled}}<details><summary>Como recuperar a comunicação</summary>
<ol><li>Confirme o computador, a data e a origem do sinal. Se houve uma recusa de registro, confira o motivo primeiro.</li>
<li>No Windows, consulte <code>Get-Service -Name patchd-agent</code> como administrador. Se estiver parado e a execução for autorizada, use <code>Start-Service -Name patchd-agent</code>.</li>
<li>Se o serviço estiver ativo, confira a URL, a porta e o acesso ao servidor ou relé. Se o serviço ou o arquivo estiver ausente, confira a quarentena e use o instalador oficial sem apagar a identidade do computador.</li>
<li>Confirme um novo contato no inventário. Enquanto o agente estiver sem comunicação, ele não recebe tarefas do PatchD.</li></ol></details>
<div class="tabela"><table><thead><tr><th>Computador</th><th>Último contato</th><th>Atividade posterior</th><th>O que verificar</th></tr></thead>
<tbody>{{range .Stalled}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a><br><small class="muted">{{.System}}</small></td><td class="nowrap">{{.Seen}}</td><td><b>{{.Group.Label}}</b>{{range .Signs}}<br>{{.}}{{end}}</td><td>{{.Group.Advice}}{{if .Link}} <a href="{{.Link}}">{{.LinkText}}</a>{{end}}</td></tr>{{end}}</tbody></table></div>{{if gt .StalledFound (len .Stalled)}}{{if .See}}{{template "cobertura-paginas" .}}{{else}}<p><a href="?ver=parados#parados">Ver todos os {{.NStalled}} →</a></p>{{end}}{{end}}
{{else}}<p class="muted">Nenhum computador com esses filtros.</p>{{end}}</div>{{end}}
{{if or (eq .See "faltam") (and (eq .See "") .Missing)}}<div class="card" id="faltam"><div class="card-cab"><h2>Sem o agente</h2><span class="muted">{{.NMissing}} · <a href="?ver=dispensados">{{.NExempt}} dispensado{{if ne .NExempt 1}}s{{end}}</a></span></div>
{{if .Missing}}<p class="muted">Para instalar em muitos: a <a href="/painel/configuracao?aba=agente">GPO com o instalador</a> alcança os que ligarem na rede. Num só, dois cliques no arquivo.</p>
<div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>IP</th><th>Quem o viu</th><th></th></tr></thead>
<tbody>{{range .Missing}}<tr><td><b>{{.Name}}</b></td><td>{{.System}}</td><td><code>{{.IP}}</code></td><td>{{range $i, $s := .Signs}}{{if $i}}<br>{{end}}{{$s}}{{end}}</td><td class="nowrap">{{if .Link}}<a class="btn" href="{{.Link}}">{{.LinkText}}</a>{{end}}{{if .Exempt}} <form class="inline" method="post" action="/painel/inventario/sem-agente/dispensar"><input type="hidden" name="nome" value="{{.Exempt}}"><button class="sec" type="submit" title="Não precisa do agente: sai da conta">Dispensar</button></form>{{end}}</td></tr>{{end}}</tbody></table></div>{{if gt .NMissing (len .Missing)}}{{if .See}}{{template "cobertura-paginas" .}}{{else}}<p><a href="?ver=faltam#faltam">Ver todos os {{.NMissing}} →</a></p>{{end}}{{end}}
{{else}}<p class="muted">Nenhum{{if .Q}} com essa busca{{end}}.</p>{{end}}</div>{{end}}
{{if eq .See "dispensados"}}<div class="card" id="dispensados"><div class="card-cab"><h2>Dispensados do agente</h2><span class="muted">{{.NExempt}} computador{{if ne .NExempt 1}}es{{end}}</span></div>
<p class="muted">Quem não precisa do patchd, como um servidor cuidado por outra ferramenta. Não contam na cobertura.</p>
{{if .Admin}}<form class="lote" method="post" action="/painel/inventario/sem-agente/dispensar"><input type="hidden" name="volta" value="dispensados">
<label>Nome, ou o começo com * <input name="nome" maxlength="64" required placeholder="SRV-*"></label> <label>Motivo <input name="motivo" maxlength="{{.MaxReason}}" placeholder="Ex.: servidores, cuidados pela infraestrutura"></label> <button type="submit">Dispensar</button></form>{{end}}
{{if .Exemptions}}<div class="tabela"><table><thead><tr><th>Nome</th><th>Computadores</th><th>Motivo</th><th>Quem</th>{{if .Admin}}<th></th>{{end}}</tr></thead>
<tbody>{{range .Exemptions}}<tr><td><code>{{.Name}}</code></td><td class="num">{{.N}}</td><td class="col-texto">{{.Reason}}</td><td>{{.By}}<br><small class="muted">{{.At}}</small></td>{{if $.Admin}}<td><form class="inline" method="post" action="/painel/inventario/sem-agente/contar"><input type="hidden" name="nome" value="{{.Name}}"><button class="sec" type="submit">Voltar a contar</button></form></td>{{end}}</tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Ninguém.</p>{{end}}
{{if .Exempted}}<h3>Os computadores</h3><div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>IP</th><th>Quem o viu</th><th>Dispensado por</th></tr></thead><tbody>{{range .Exempted}}<tr><td><b>{{.Name}}</b></td><td>{{.System}}</td><td><code>{{.IP}}</code></td><td>{{range $i, $s := .Signs}}{{if $i}}<br>{{end}}{{$s}}{{end}}</td><td><code>{{.Exempt}}</code></td></tr>{{end}}</tbody></table></div>{{template "cobertura-paginas" .}}{{end}}</div>{{end}}
{{if and (eq .See "") (not .Missing) .NExempt}}<p class="muted"><a href="?ver=dispensados">{{.NExempt}} dispensado{{if ne .NExempt 1}}s{{end}} do agente</a></p>{{end}}
{{if eq .See "silencio"}}<div class="card" id="silencio"><div class="card-cab"><h2>Em silêncio</h2><span class="muted">{{.NQuiet}}</span></div>
<p class="muted">Têm o agente, não falam há mais de 7 dias, e nenhuma outra fonte os viu ligados: desligados, guardados, fora da rede sem o relé, ou já fora de uso. Os que não voltam podem ser aposentados.</p>{{template "cobertura-maquinas" .Quiet}}{{template "cobertura-paginas" .}}</div>{{end}}
{{if eq .See "fora-de-uso"}}<div class="card" id="fora-de-uso"><div class="card-cab"><h2>Na lista, e parecem fora de uso</h2><span class="muted">{{.NUnused}}</span></div>
<p class="muted">Sem o agente, e a lista diz que ninguém entra neles há mais de 90 dias. Não contam na cobertura. No AD, são contas a limpar.</p>
{{if .Unused}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>Último uso, pela lista</th></tr></thead><tbody>{{range .Unused}}<tr><td><b>{{.Name}}</b></td><td>{{.System}}</td><td>{{.Used}}</td></tr>{{end}}</tbody></table></div>{{template "cobertura-paginas" .}}{{else}}<p class="muted">Nenhum.</p>{{end}}</div>{{end}}
{{if eq .See "fora-da-lista"}}<div class="card" id="fora-da-lista"><div class="card-cab"><h2>Com o agente, e fora da lista</h2><span class="muted">{{.NExtra}}</span></div>
<p class="muted">Computador novo, fora do domínio, com outro nome, ou que não devia estar aqui.</p>{{template "cobertura-maquinas" .Extra}}{{template "cobertura-paginas" .}}</div>{{end}}
{{template "fim"}}`))

var _ = template.Must(pages.New("cobertura-maquinas").Parse(`{{if .}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Sistema</th><th>IP</th><th>O agente falou</th></tr></thead><tbody>{{range .}}<tr><td><a href="{{.Href}}"><b>{{.Name}}</b></a></td><td>{{.System}}</td><td><code>{{.IP}}</code></td><td class="nowrap">{{.Seen}}</td></tr>{{end}}</tbody></table></div>{{else}}<p class="muted">Nenhum.</p>{{end}}`))

var _ = template.Must(pages.New("cobertura-paginas").Parse(`{{if .Shown}}<nav class="paginas" aria-label="páginas"><span class="muted">{{.Shown}}</span>{{if .Prev}}<a href="{{.Prev}}">‹ anterior</a>{{end}}{{if .Next}}<a href="{{.Next}}">próxima ›</a>{{end}}</nav>{{end}}`))
