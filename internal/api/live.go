package api

import (
	"cmp"
	"context"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/srvhealth"
	"github.com/tasantiago/patchd/internal/store"
)

// Monitoramento › Ao vivo (Fase 8 do PLANO, D3): o parque agora, em mostradores (gauge),
// números e gráficos. "Ao vivo" sem JavaScript: a página se recarrega sozinha (Refresh, a
// <meta http-equiv="refresh"> do topo) no intervalo escolhido, ou fica parada. Uma consulta que
// falha não derruba a página: o mostrador fica vazio com "—" e a página diz o que faltou.

// liveEvery: os intervalos de recarga oferecidos (segundos); o padrão é o do meio.
var liveEvery = []int{15, 30, 60}

const liveJobsWin = 24 * time.Hour

// liveWindow: o "agora" do Ao vivo (B9g). O agente mede a cada minuto, mas só manda no
// check-in: a cada PATCHD_CHECKIN_MINUTES (padrão dos agentes: 1 hora), com ±10% de sorteio, ou
// antes, por mudança (docs/monitoramento.md, M1). Uma máquina ligada falou dentro do intervalo
// (com a folga do sorteio e 5 minutos), e a amostra mais recente dela é desse prazo. Uma janela
// de minutos contaria só as que fizeram check-in há pouco (umas 8% com o intervalo de 1 hora).
func liveWindow(checkinMinutes int) time.Duration {
	if checkinMinutes <= 0 {
		checkinMinutes = 60
	}
	return time.Duration(checkinMinutes)*time.Minute*11/10 + 5*time.Minute
}

// liveSeriesWin: o período dos gráficos por minuto: o dobro do "agora", em horas inteiras, de 1
// a 6 (com o check-in de hora em hora, 3 horas: a parte de trás já está completa).
func liveSeriesWin(window time.Duration) time.Duration {
	h := (2*window + time.Hour - 1) / time.Hour
	return min(max(h, 1), 6) * time.Hour
}

// liveSpan: a duração do "agora" em palavras ("1 h 11 min", "10 min").
func liveSpan(d time.Duration) string {
	m := int(d.Round(time.Minute) / time.Minute)
	switch {
	case m < 60:
		return strconv.Itoa(m) + " min"
	case m%60 == 0:
		return strconv.Itoa(m/60) + " h"
	}
	return fmt.Sprintf("%d h %d min", m/60, m%60)
}

// liveTopRow: uma linha das listas "onde agir agora".
type liveTopRow struct {
	Name, Href, Value string
	Pct               int    // a barra (0 a 100): o uso de CPU, ou o espaço ocupado do volume mais cheio
	Class             string // lt-ok, lt-atencao, lt-critico
}

// liveTopN: quantas máquinas cada lista mostra.
const liveTopN = 10

// liveAlertsN: quantos alertas abertos a página mostra (os mais novos).
const liveAlertsN = 10

// Os jobs que acabaram de terminar (D11): os liveFinishedN mais recentes dos últimos
// liveFinishedWin, para acompanhar uma campanha rodando.
const (
	liveFinishedN   = 10
	liveFinishedWin = 30 * time.Minute
)

// liveFinishedRow: um job terminado na lista do Ao vivo.
type liveFinishedRow struct {
	Name, Href, Type, State, Level, When string
}

// liveFinished: as linhas dos jobs terminados (já vêm do mais recente para o mais velho).
func liveFinished(list []store.JobRow, names map[string]string, now time.Time) []liveFinishedRow {
	out := make([]liveFinishedRow, 0, len(list))
	for _, j := range list {
		r := liveFinishedRow{Name: liveName(j.MachineID, names), Href: "/painel/maquinas/" + j.MachineID + "?aba=tarefas",
			Type: typeLabel(j.Type), State: stateLabel(j.State), Level: "atencao"}
		switch j.State {
		case jobs.StateDone:
			r.Level = "ok"
		case jobs.StateFailed, jobs.StateRejected, jobs.StateExpired:
			r.Level = "erro"
		}
		if j.FinishedAt != nil {
			r.When = ago(now.Sub(*j.FinishedAt))
		}
		out = append(out, r)
	}
	return out
}

// liveAlertRow: um alerta aberto na lista do Ao vivo.
type liveAlertRow struct {
	Name, Href, Label, Value, Since string
	Acked                           bool
}

// liveAlerts: as linhas dos alertas abertos (já vêm do mais novo para o mais velho).
func liveAlerts(list []store.PerfAlert, names map[string]string, now time.Time) []liveAlertRow {
	out := make([]liveAlertRow, 0, len(list))
	for _, al := range list {
		out = append(out, liveAlertRow{Name: liveName(al.MachineID, names), Href: "/painel/maquinas/" + al.MachineID + "?aba=desempenho",
			Label: metricLabel(al.Metric, al.Target), Value: metricValue(al.Metric, al.Last), Since: "há " + span(now.Sub(al.OpenedAt)), Acked: al.AckAt != nil})
	}
	return out
}

func liveName(id string, names map[string]string) string {
	if n := names[id]; n != "" {
		return n
	}
	return short(id)
}

// liveTops: as máquinas com mais CPU e as com menos disco livre agora (a amostra mais recente de
// cada uma), as piores primeiro; empate, pelo nome.
func liveTops(latest []store.LiveLatest, names map[string]string, diskLimit float64) (cpu, disk []liveTopRow) {
	byCPU := slices.Clone(latest)
	slices.SortFunc(byCPU, func(x, y store.LiveLatest) int {
		return cmp.Or(cmp.Compare(y.CPU, x.CPU), strings.Compare(liveName(x.MachineID, names), liveName(y.MachineID, names)))
	})
	cpuBands := gaugeBands{Ok: 60, Warn: 85}
	for _, l := range byCPU[:min(liveTopN, len(byCPU))] {
		cpu = append(cpu, liveTopRow{Name: liveName(l.MachineID, names), Href: "/painel/maquinas/" + l.MachineID + "?aba=desempenho",
			Value: pctLabel(l.CPU), Pct: int(math.Round(math.Max(0, math.Min(100, l.CPU)))), Class: "lt" + strings.TrimPrefix(cpuBands.class(l.CPU), "g")})
	}
	var withDisk []store.LiveLatest
	for _, l := range latest {
		if l.MinDisk >= 0 {
			withDisk = append(withDisk, l)
		}
	}
	slices.SortFunc(withDisk, func(x, y store.LiveLatest) int {
		return cmp.Or(cmp.Compare(x.MinDisk, y.MinDisk), strings.Compare(liveName(x.MachineID, names), liveName(y.MachineID, names)))
	})
	for _, l := range withDisk[:min(liveTopN, len(withDisk))] {
		class := "lt-ok"
		switch {
		case l.MinDisk < diskLimit:
			class = "lt-critico"
		case l.MinDisk < 2*diskLimit:
			class = "lt-atencao"
		}
		disk = append(disk, liveTopRow{Name: liveName(l.MachineID, names), Href: "/painel/maquinas/" + l.MachineID + "?aba=desempenho",
			Value: pctLabel(l.MinDisk) + " livre", Pct: int(math.Round(math.Max(0, math.Min(100, 100-l.MinDisk)))), Class: class})
	}
	return cpu, disk
}

// liveBuilding: as contas de um prédio do patrimônio agora.
type liveBuilding struct {
	ID            int64
	Name          string
	Total, Online int // máquinas localizadas no prédio; as que falaram dentro do "agora" (liveWindow)
	CompOK, CompN int // em dia e avaliadas (sem a conformidade: zero e zero)
}

// liveBuildingsMax: quantos prédios a página mostra (os de pior situação; o resto, pela
// Implantação). Uma TV com cem mostradores não ajuda ninguém.
const liveBuildingsMax = 24

// liveBuildingView: um prédio na grade.
type liveBuildingView struct {
	Name, Href   string
	Online, Comp gauge
}

// liveBuildings: as contas por prédio. Só lê o parque localizado quando há prédio no
// patrimônio atual (sem patrimônio, nada a mostrar e nenhuma leitura a mais). comp: o estado de
// conformidade por máquina (nil: sem conformidade). As máquinas sem prédio voltam em unlocated.
func (a *api) liveBuildings(ctx context.Context, now time.Time, window time.Duration, comp map[string]string) (out []liveBuilding, unlocated int, err error) {
	bs, err := a.store.Buildings(ctx)
	if err != nil {
		return nil, 0, err
	}
	if !slices.ContainsFunc(bs, func(b store.Building) bool { return b.Present }) {
		return nil, 0, nil
	}
	fleet, _, err := a.fleetLocations(ctx)
	if err != nil {
		return nil, 0, err
	}
	names := make(map[int64]string, len(bs))
	for _, b := range bs {
		names[b.ID] = b.Name
	}
	by := map[int64]*liveBuilding{}
	for _, e := range fleet {
		id := e.Loc.BuildingID
		if id == 0 {
			unlocated++
			continue
		}
		b := by[id]
		if b == nil {
			b = &liveBuilding{ID: id, Name: cmp.Or(names[id], e.Loc.Building)}
			by[id] = b
		}
		b.Total++
		if !e.LastSeen.IsZero() && !e.LastSeen.Before(now.Add(-window)) {
			b.Online++
		}
		if st, ok := comp[e.ID]; ok {
			b.CompN++
			if st == "em_dia" {
				b.CompOK++
			}
		}
	}
	for _, b := range by {
		out = append(out, *b)
	}
	sortLiveBuildings(out)
	return out, unlocated, nil
}

// sortLiveBuildings: os de pior situação primeiro: menos online, depois menos em dia (sem
// avaliação, antes: cmp.Compare põe o NaN na frente), depois o nome e o ID (dois prédios nunca
// empatam: a ordem é a mesma a cada recarga).
func sortLiveBuildings(l []liveBuilding) {
	slices.SortFunc(l, func(x, y liveBuilding) int {
		return cmp.Or(cmp.Compare(livePct(x.Online, x.Total), livePct(y.Online, y.Total)),
			cmp.Compare(livePct(x.CompOK, x.CompN), livePct(y.CompOK, y.CompN)),
			strings.Compare(x.Name, y.Name), cmp.Compare(x.ID, y.ID))
	})
}

// liveBuildingViews: os mostradores dos prédios (até liveBuildingsMax) e quantos ficaram fora.
func liveBuildingViews(bs []liveBuilding, compKnown bool) ([]liveBuildingView, int) {
	var out []liveBuildingView
	for _, b := range bs[:min(liveBuildingsMax, len(bs))] {
		href := "/painel/inventario?" + url.Values{"predio": {b.Name}}.Encode()
		on := livePct(b.Online, b.Total)
		c := livePct(b.CompOK, b.CompN)
		compared := "não veio nesta leitura"
		if compKnown {
			compared = fmt.Sprintf("%d de %d avaliados", b.CompOK, b.CompN)
		}
		v := liveBuildingView{Name: b.Name, Href: href,
			Online: newGauge("Online agora", on, b.Total > 0, pctLabel(on), fmt.Sprintf("%d de %d", b.Online, b.Total), gaugeBands{Ok: 80, Warn: 50, HigherBetter: true}),
			Comp:   newGauge("Em dia", c, compKnown && b.CompN > 0, pctLabel(c), compared, gaugeBands{Ok: 90, Warn: 70, HigherBetter: true})}
		v.Online.Href, v.Comp.Href = href, href
		// O leitor de tela ouve vinte mostradores "Online agora": o nome do prédio vai junto.
		v.Online.Aria, v.Comp.Aria = b.Name+" · "+v.Online.Aria, b.Name+" · "+v.Comp.Aria
		out = append(out, v)
	}
	return out, len(bs) - len(out)
}

type liveKPI struct {
	Label, Value, Sub, Href, Color string
}

type liveOpt struct {
	Label, Href string
	Active      bool
}

type liveView struct {
	pageBase
	AsOf          string
	Every         int
	Paused        bool
	TV            bool      // modo TV: sem o menu, mostradores maiores (uma tela da equipe)
	Options       []liveOpt // os intervalos e o pausar
	Gauges        []gauge
	KPIs          []liveKPI
	Machines      liveLine
	Perf          liveLine
	Jobs          liveBars
	TopCPU        []liveTopRow
	TopDisk       []liveTopRow
	Finished      []liveFinishedRow // os jobs que acabaram de terminar
	Alerts        []liveAlertRow    // os alertas abertos mais novos
	AlertsMore    int               // abertos além dos mostrados
	Buildings     []liveBuildingView
	BuildingsMore int     // os prédios que ficaram fora da grade
	Unlocated     int     // máquinas sem prédio
	Server        []gauge // a saúde do servidor (só o admin; vazio sem o monitor ou sem minuto medido)
	ServerAt      string  // o minuto medido
	Issues        []string
	SeriesNote    string          // os gráficos por minuto se completam com os check-ins
	Show          map[string]bool // os blocos que a conta escolheu ver (live_preferences.go)
	Blocks        []liveBlock     // as opções do Personalizar (as do admin só para o admin)
	AnyShown      bool
}

// Shows: o bloco k está ligado.
func (v liveView) Shows(k string) bool { return v.Show[k] }

// liveServer: os mostradores da saúde do servidor, do último minuto que o monitor mediu (até 3
// minutos atrás; mais velho que isso, o monitor parou e a página não mostra o retrato velho).
func liveServer(m *srvhealth.Monitor, now time.Time) ([]gauge, time.Time) {
	if m == nil {
		return nil, time.Time{}
	}
	pts := m.Points(now.Add(-3 * time.Minute))
	if len(pts) == 0 {
		return nil, time.Time{}
	}
	p := pts[len(pts)-1]
	known := func(v float64) bool { return v >= 0 }
	disk := float64(srvhealth.Unknown)
	if known(p.DiskFreePct) {
		disk = 100 - p.DiskFreePct
	}
	pool := p.PoolPct()
	g := []gauge{
		newGauge("CPU do servidor", p.CPUPct, known(p.CPUPct), pctLabel(p.CPUPct), "o processo do patchd", gaugeBands{Ok: 70, Warn: 90}),
		newGauge("Memória do servidor", p.MemPct, known(p.MemPct), pctLabel(p.MemPct), "do limite do processo", gaugeBands{Ok: 75, Warn: 90}),
		newGauge("Conexões do banco", pool, known(pool), pctLabel(pool), fmt.Sprintf("%d de %d em uso, pico do minuto", p.PoolInUse, p.PoolMax), gaugeBands{Ok: 70, Warn: 90}),
		newGauge("Disco do servidor", disk, known(disk), pctLabel(disk), "ocupado, na pasta de dados mais cheia", gaugeBands{Ok: 80, Warn: 90}),
	}
	for i := range g {
		g[i].Href = "/painel/configuracao?aba=saude"
	}
	return g, p.At
}

// DefaultLiveCacheTTL: quanto uma leitura da página Ao vivo serve às seguintes. Com a página
// aberta em várias abas e TVs, recarregando a cada 15 s, cada recarga faria todas as consultas
// (a conformidade inclusive); com a cópia, o banco vê no máximo uma leitura a cada 10 s.
const DefaultLiveCacheTTL = 10 * time.Second

type liveCache struct {
	ttl time.Duration // 0: desligado (os testes e o servidor em memória)

	mu   sync.Mutex
	data liveData
	at   time.Time
}

// WithLiveCache liga a cópia da leitura da página Ao vivo por ttl.
func WithLiveCache(ttl time.Duration) Option {
	return func(a *api) { a.live.ttl = ttl }
}

// liveRead: a leitura, da cópia se ela ainda vale. O mutex fica preso durante a leitura de
// propósito: dez telas recarregando juntas fazem uma leitura, não dez.
func (a *api) liveRead(ctx context.Context, now time.Time) liveData {
	c := &a.live
	if c.ttl <= 0 {
		return a.readLive(ctx, now)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && !now.Before(c.at) && now.Sub(c.at) < c.ttl {
		return c.data
	}
	// Sem o cancelamento de quem pediu: a leitura serve a todos os que esperam o mutex.
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), complianceTimeout)
	defer cancel()
	c.data, c.at = a.readLive(qctx, now), now
	return c.data
}

// liveData: o que a página mostra, lido de uma vez.
type liveData struct {
	window        time.Duration // o "agora" desta leitura (liveWindow)
	fleet         store.LiveFleet
	fleetOK       bool
	series        []store.LivePerfPoint
	latest        []store.LiveLatest
	perfOK        bool
	jobs          []store.LiveJobsHour
	finished      []store.JobRow // os terminados há pouco (liveFinishedWin, os liveFinishedN mais recentes)
	jobsOK        bool
	alertsOpen    int
	alerts        []store.PerfAlert // os abertos mais novos (liveAlertsN)
	alertsOK      bool
	waiting       int
	waitingOK     bool
	screens       int
	compOK, compN int // em dia e avaliadas
	compKnown     bool
	names         map[string]string // ID → nome da máquina (as listas "onde agir")
	buildings     []liveBuilding
	unlocated     int
	issues        []string
}

func (a *api) readLive(ctx context.Context, now time.Time) liveData {
	d := liveData{window: liveWindow(a.checkinMinutes())}
	fail := func(area string, err error) {
		d.issues = append(d.issues, area+": dados indisponíveis nesta leitura.")
		a.logger.Error("ao vivo: consulta indisponível", "area", area, "error", err)
	}
	var err error
	if d.fleet, err = a.store.LiveFleet(ctx, now, d.window); err != nil {
		fail("Parque", err)
	} else {
		d.fleetOK = true
	}
	if d.series, err = a.store.LivePerfSeries(ctx, now.Add(-liveSeriesWin(d.window))); err != nil {
		fail("Desempenho", err)
	} else if d.latest, err = a.store.LivePerfLatest(ctx, now.Add(-d.window)); err != nil {
		fail("Desempenho", err)
	} else {
		d.perfOK = true
	}
	if d.jobs, err = a.store.LiveJobsPerHour(ctx, now.Add(-liveJobsWin)); err != nil {
		fail("Jobs", err)
	} else if d.finished, err = a.store.LiveJobsFinished(ctx, now.Add(-liveFinishedWin), liveFinishedN); err != nil {
		fail("Jobs", err)
	} else {
		d.jobsOK = true
	}
	if d.alertsOpen, _, err = a.store.PerfAlertCounts(ctx); err != nil {
		fail("Alertas", err)
	} else if d.alerts, err = a.store.PerfAlerts(ctx, store.PerfAlertFilter{OpenOnly: true, Limit: liveAlertsN}); err != nil {
		fail("Alertas", err)
	} else {
		d.alertsOK = true
	}
	if l, err := a.store.SelfServiceRequests(ctx, store.RequestFilter{Waiting: true, Limit: ssSuggestCount}); err != nil {
		fail("Autoatendimento", err)
	} else {
		d.waiting, d.waitingOK = len(l), true
	}
	if a.screen != nil {
		d.screens = len(a.screen.Open())
	}
	if (d.perfOK && len(d.latest) > 0) || len(d.alerts) > 0 || len(d.finished) > 0 {
		if d.names, err = a.machineNames(ctx); err != nil {
			fail("Nomes das máquinas", err)
		}
	}
	var comp map[string]string // estado de conformidade por máquina (os prédios)
	if a.compliance != nil {
		if fleet, err := a.compliance.Fleet(ctx); err != nil {
			if ctx.Err() == nil {
				fail("Conformidade", err)
			}
		} else {
			d.compKnown, d.compN = true, len(fleet.Machines)
			comp = make(map[string]string, len(fleet.Machines))
			for _, m := range fleet.Machines {
				comp[m.MachineID] = m.State
				if m.State == "em_dia" {
					d.compOK++
				}
			}
		}
	}
	if d.buildings, d.unlocated, err = a.liveBuildings(ctx, now, d.window, comp); err != nil {
		fail("Prédios", err)
	}
	return d
}

func livePct(n, total int) float64 {
	if total <= 0 {
		return math.NaN()
	}
	return 100 * float64(n) / float64(total)
}

// liveGauges: os mostradores.
func liveGauges(d liveData, diskLimit float64) []gauge {
	online := livePct(d.fleet.SeenNow, d.fleet.Total)
	w := liveSpan(d.window)
	comp := livePct(d.compOK, d.compN)
	cpu := store.LiveAvg(d.latest, func(l store.LiveLatest) float64 { return l.CPU })
	mem := store.LiveAvg(d.latest, func(l store.LiveLatest) float64 { return l.Mem })
	withDisk, critical := 0, 0
	for _, l := range d.latest {
		if l.MinDisk >= 0 {
			withDisk++
			if l.MinDisk < diskLimit {
				critical++
			}
		}
	}
	disk := livePct(critical, withDisk)
	sub := func(read bool, text string) string { // sem a leitura, "0 de 0" pareceria a resposta
		if !read {
			return "não veio nesta leitura"
		}
		return text
	}
	g := []gauge{
		newGauge("Online agora", online, d.fleetOK && d.fleet.Total > 0, pctLabel(online),
			sub(d.fleetOK, fmt.Sprintf("%d de %d falaram nos últimos %s (o intervalo de check-in)", d.fleet.SeenNow, d.fleet.Total, w)), gaugeBands{Ok: 80, Warn: 50, HigherBetter: true}),
		newGauge("Em dia", comp, d.compKnown && d.compN > 0, pctLabel(comp),
			sub(d.compKnown, fmt.Sprintf("%d de %d equipamentos avaliados", d.compOK, d.compN)), gaugeBands{Ok: 90, Warn: 70, HigherBetter: true}),
		newGauge("CPU média", cpu, d.perfOK && len(d.latest) > 0, pctLabel(cpu),
			sub(d.perfOK, fmt.Sprintf("de %d máquinas, a medida mais recente de cada (até %s)", len(d.latest), w)), gaugeBands{Ok: 60, Warn: 85}),
		newGauge("Memória média", mem, d.perfOK && len(d.latest) > 0, pctLabel(mem),
			sub(d.perfOK, fmt.Sprintf("de %d máquinas, a medida mais recente de cada (até %s)", len(d.latest), w)), gaugeBands{Ok: 70, Warn: 90}),
		newGauge("Disco crítico", disk, d.perfOK && withDisk > 0, strconv.Itoa(critical),
			sub(d.perfOK, fmt.Sprintf("máquinas com um volume abaixo de %s livre, de %d", pctLabel(diskLimit), withDisk)), gaugeBands{Ok: 5, Warn: 15}),
	}
	g[0].Href, g[1].Href, g[2].Href, g[3].Href, g[4].Href = "/painel/parque", "/painel/parque?estado=em_dia", "/painel/alertas?medida=cpu",
		"/painel/alertas?medida=mem", "/painel/alertas?medida=disk"
	return g
}

func liveCount(n int, ok bool) string {
	if !ok {
		return "—"
	}
	return strconv.Itoa(n)
}

func (a *api) livePage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := a.now()
	v := liveView{pageBase: a.base(r, "Ao vivo", "aovivo"), AsOf: a.stamp(now), Every: liveEvery[1], Paused: q.Get("pausa") == "1", TV: q.Get("tv") == "1"}
	tv := ""
	if v.TV {
		tv = "&tv=1"
	}
	if n, err := strconv.Atoi(q.Get("a")); err == nil {
		for _, e := range liveEvery {
			if n == e {
				v.Every = e
			}
		}
	}
	if !v.Paused {
		v.Refresh = v.Every
	}
	if a.livePreferences(w, r, &v) {
		return
	}
	for _, e := range liveEvery {
		v.Options = append(v.Options, liveOpt{Label: fmt.Sprintf("a cada %d s", e), Href: fmt.Sprintf("/painel/ao-vivo?a=%d%s", e, tv), Active: !v.Paused && e == v.Every})
	}
	v.Options = append(v.Options, liveOpt{Label: "pausar", Href: fmt.Sprintf("/painel/ao-vivo?a=%d&pausa=1%s", v.Every, tv), Active: v.Paused})
	if !v.AnyShown {
		// Tudo oculto: nada a ler (a página só oferece o Personalizar).
		a.render(w, r, http.StatusOK, livePageName(v.TV), v)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	d := a.liveRead(ctx, now)
	if r.Context().Err() != nil {
		return // quem pediu foi embora (a recarga seguinte já vem)
	}
	v.Issues = d.issues
	pol := a.monitorPolicy()
	v.Gauges = liveGauges(d, pol.DiskFreePct)
	v.TopCPU, v.TopDisk = liveTops(d.latest, d.names, pol.DiskFreePct)
	v.Alerts = liveAlerts(d.alerts, d.names, now)
	v.Finished = liveFinished(d.finished, d.names, now)
	v.AlertsMore = max(0, d.alertsOpen-len(v.Alerts))
	v.Buildings, v.BuildingsMore = liveBuildingViews(d.buildings, d.compKnown)
	if len(v.Buildings) > 0 {
		v.Unlocated = d.unlocated
	}
	if v.Admin {
		var at time.Time
		if v.Server, at = liveServer(a.health, now); len(v.Server) > 0 {
			v.ServerAt = a.stamp(at)
		}
	}
	v.KPIs = []liveKPI{
		{Label: "Jobs em execução", Value: liveCount(d.fleet.JobsRunning, d.fleetOK), Sub: fmt.Sprintf("%s na fila", liveCount(d.fleet.JobsPending, d.fleetOK)), Href: "/painel/jobs", Color: "v-azul"},
		{Label: "Alertas abertos", Value: liveCount(d.alertsOpen, d.alertsOK), Sub: "de desempenho", Href: "/painel/alertas", Color: "v-laranja"},
		{Label: "Tela remota", Value: strconv.Itoa(d.screens), Sub: "sessões abertas agora", Href: "/painel/inventario/acesso-remoto", Color: "v-azul"},
		{Label: "Aguardando a TI", Value: liveCount(d.waiting, d.waitingOK), Sub: "pedidos do autoatendimento", Href: "/painel/autoatendimento#aprovacao", Color: "v-laranja"},
	}
	for i := range v.KPIs {
		if v.KPIs[i].Value == "0" {
			v.KPIs[i].Color = "" // zero não chama a atenção de ninguém
		}
	}
	loc := a.panelLocation()
	from := now.Add(-liveSeriesWin(d.window))
	v.Machines = liveMachinesChart(d.series, d.fleet.Total, from, now, loc)
	v.Perf = livePerfChart(d.series, from, now, loc)
	v.SeriesNote = fmt.Sprintf("As máquinas medem a cada minuto e mandam as medidas no check-in (a cada %s, ou antes quando algo muda): os minutos mais recentes vão sendo preenchidos.",
		liveSpan(time.Duration(cmp.Or(a.checkinMinutes(), 60))*time.Minute))
	v.Jobs = liveJobsChart(d.jobs, now, loc)
	a.render(w, r, http.StatusOK, livePageName(v.TV), v)
}

func livePageName(tv bool) string {
	if tv {
		return "ao-vivo-tv"
	}
	return "ao-vivo"
}

var liveTemplates = `
{{define "lc-eixos"}}{{range .Grid}}<line class="lc-grade" x1="44" x2="590" y1="{{.}}" y2="{{.}}"/>{{end}}{{range .YLabels}}<text class="lc-rot" x="{{.X}}" y="{{.Y}}" text-anchor="end">{{.Text}}</text>{{end}}{{range .XLabels}}<text class="lc-rot" x="{{.X}}" y="{{.Y}}" text-anchor="middle">{{.Text}}</text>{{end}}{{end}}
{{define "ao-vivo"}}{{template "topo" .}}{{template "ao-vivo-corpo" .}}{{template "fim"}}{{end}}
{{define "ao-vivo-tv"}}<!doctype html>
<html lang="pt-BR"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>Ao vivo · {{.Brand}}</title>{{if .Refresh}}<meta http-equiv="refresh" content="{{.Refresh}}">{{end}}` + faviconLink + `
` + styleLink + `</head><body class="tv"><main id="conteudo">{{template "ao-vivo-corpo" .}}</main></body></html>{{end}}
{{define "ao-vivo-corpo"}}<div class="aovivo{{if .TV}} aovivo-tv{{end}}">
<div class="dash-cab"><div><p class="dash-eyebrow">{{if .TV}}{{.Brand}} · {{end}}Monitoramento</p><h1>Ao vivo</h1><p class="muted">O parque agora. {{if .Paused}}Recarga pausada.{{else}}A página se atualiza sozinha a cada {{.Every}} segundos.{{end}}</p></div>
<div class="dash-atualizacao"><span class="muted">Lido em {{.AsOf}}</span><nav class="abas aovivo-recarga" aria-label="recarga da página">{{range .Options}}<a href="{{.Href}}"{{if .Active}} class="ativa" aria-current="true"{{end}}>{{.Label}}</a>{{end}}</nav>{{if .TV}}<a class="btn" href="/painel/ao-vivo">sair do modo TV</a>{{else}}<a class="btn" href="/painel/ao-vivo?tv=1&amp;a={{.Every}}">modo TV</a>{{end}}</div></div>
<details class="dash-personalizar aovivo-personalizar"><summary>Personalizar</summary><form method="get" action="/painel/ao-vivo"><input type="hidden" name="personalizar" value="1"><input type="hidden" name="a" value="{{.Every}}">{{if .Paused}}<input type="hidden" name="pausa" value="1">{{end}}{{if .TV}}<input type="hidden" name="tv" value="1">{{end}}<fieldset><legend>Escolha o que esta página mostra para você, neste navegador</legend><div class="dash-opcoes">{{range .Blocks}}<label><input type="checkbox" name="bloco" value="{{.Key}}"{{if .Enabled}} checked{{end}}> {{.Label}}</label>{{end}}</div></fieldset><div class="dash-config-acoes"><button type="submit">Salvar seleção</button><a class="btn" href="/painel/ao-vivo?personalizar=restaurar&amp;a={{.Every}}{{if .Paused}}&amp;pausa=1{{end}}{{if .TV}}&amp;tv=1{{end}}">Mostrar tudo</a></div></form></details>
{{if not .AnyShown}}<p class="aviso atencao">Todos os blocos estão ocultos. Abra <strong>Personalizar</strong> para escolher o que acompanhar.</p>{{end}}
{{if .Issues}}<div class="aviso atencao" role="status"><strong>Parte dos dados não veio nesta leitura</strong><ul>{{range .Issues}}<li>{{.}}</li>{{end}}</ul><span>O que faltou aparece como —, sem assumir zero.</span></div>{{end}}
{{if .Shows "mostradores"}}<div class="card"><div class="aovivo-gauges">{{range .Gauges}}{{template "gauge" .}}{{end}}</div></div>{{end}}
{{if .Shows "numeros"}}<ul class="kpis aovivo-kpis">{{range .KPIs}}<li><a class="kpi" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{.Color}}">{{.Value}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>{{end}}
{{if .Shows "graficos"}}<p class="muted aovivo-nota">{{.SeriesNote}}</p><div class="aovivo-grade">
{{with .Machines}}<section class="card"><div class="card-cab"><h2>{{.Title}}</h2></div>{{if .Empty}}<p class="muted">Nenhuma amostra no período.</p>{{else}}<svg class="lc" viewBox="0 0 600 170" role="img" aria-label="{{.Aria}}">{{template "lc-eixos" .}}{{range .Series}}<path class="lc-linha {{.Class}}" d="{{.Path}}"/>{{end}}</svg><p class="lc-legenda">{{range .Series}}<span class="{{.Class}}">{{.Name}}: <strong>{{.Last}}</strong></span>{{end}}</p>{{end}}</section>{{end}}
{{with .Perf}}<section class="card"><div class="card-cab"><h2>{{.Title}}</h2></div>{{if .Empty}}<p class="muted">Nenhuma amostra no período.</p>{{else}}<svg class="lc" viewBox="0 0 600 170" role="img" aria-label="{{.Aria}}">{{template "lc-eixos" .}}{{range .Series}}<path class="lc-linha {{.Class}}" d="{{.Path}}"/>{{end}}</svg><p class="lc-legenda">{{range .Series}}<span class="{{.Class}}">{{.Name}}: <strong>{{.Last}}</strong></span>{{end}}</p>{{end}}</section>{{end}}
</div>{{end}}
{{if and .Buildings (.Shows "predios")}}<section class="card"><div class="card-cab"><h2>Por prédio</h2><a href="/painel/implantacao">implantação por prédio</a></div><p class="muted">Os prédios do patrimônio, os de pior situação primeiro.</p><div class="aovivo-predios">{{range .Buildings}}<article class="aovivo-predio"><h3><a href="{{.Href}}">{{.Name}}</a></h3><div class="aovivo-predio-g">{{template "gauge" .Online}}{{template "gauge" .Comp}}</div></article>{{end}}</div>{{if .BuildingsMore}}<p class="muted">Mais {{.BuildingsMore}} prédio(s), em situação melhor que os acima: <a href="/painel/implantacao">ver todos na Implantação</a>.</p>{{end}}{{if .Unlocated}}<p class="muted">{{.Unlocated}} máquina(s) sem prédio: o nome não casou com um bem do patrimônio.</p>{{end}}</section>{{end}}
{{if and .Server (.Shows "servidor")}}<section class="card"><div class="card-cab"><h2>O servidor</h2><span class="muted">medido em {{.ServerAt}} · <a href="/painel/configuracao?aba=saude">saúde do servidor</a></span></div><div class="aovivo-gauges aovivo-servidor">{{range .Server}}{{template "gauge" .}}{{end}}</div></section>{{end}}
{{if and .TopCPU (.Shows "listas")}}<div class="aovivo-grade">
<section class="card"><div class="card-cab"><h2>CPU mais alta agora</h2><a href="/painel/alertas?medida=cpu">alertas de CPU</a></div><ul class="dash-barras">{{range .TopCPU}}<li><a href="{{.Href}}"><span>{{.Name}}</span><strong>{{.Value}}</strong></a><div class="dash-trilho" aria-hidden="true"><span class="{{.Class}} w{{.Pct}}"></span></div></li>{{end}}</ul></section>
<section class="card"><div class="card-cab"><h2>Menos disco livre agora</h2><a href="/painel/alertas?medida=disk">alertas de disco</a></div>{{if .TopDisk}}<ul class="dash-barras">{{range .TopDisk}}<li><a href="{{.Href}}"><span>{{.Name}}</span><strong>{{.Value}}</strong></a><div class="dash-trilho" aria-hidden="true"><span class="{{.Class}} w{{.Pct}}"></span></div></li>{{end}}</ul>{{else}}<p class="muted">Nenhum volume nas medidas mais recentes.</p>{{end}}</section>
</div>{{end}}
{{if and .Alerts (.Shows "alertas")}}<section class="card"><div class="card-cab"><h2>Alertas abertos agora</h2><a href="/painel/alertas">todos os alertas</a></div><div class="tabela"><table><thead><tr><th>Máquina</th><th>Medida</th><th class="num">Agora</th><th>Aberto</th><th>Situação</th></tr></thead><tbody>{{range .Alerts}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{.Label}}</td><td class="num">{{.Value}}</td><td class="nowrap">{{.Since}}</td><td>{{if .Acked}}<span class="nivel-atencao">reconhecido</span>{{else}}<span class="nivel-erro">aberto</span>{{end}}</td></tr>{{end}}</tbody></table></div>{{if .AlertsMore}}<p class="muted">e mais {{.AlertsMore}} aberto(s): <a href="/painel/alertas">ver todos</a>.</p>{{end}}</section>{{end}}
{{if and .Finished (.Shows "terminados")}}<section class="card"><div class="card-cab"><h2>Acabaram de terminar</h2><span class="muted">jobs dos últimos 30 minutos · <a href="/painel/jobs">todos os jobs</a></span></div><div class="tabela"><table><thead><tr><th>Máquina</th><th>Job</th><th>Estado</th><th>Quando</th></tr></thead><tbody>{{range .Finished}}<tr><td><a href="{{.Href}}">{{.Name}}</a></td><td>{{.Type}}</td><td><span class="nivel-{{.Level}}">{{.State}}</span></td><td class="nowrap">{{.When}}</td></tr>{{end}}</tbody></table></div></section>{{end}}
{{if .Shows "jobs"}}{{with .Jobs}}<section class="card"><div class="card-cab"><h2>{{.Title}}</h2><a href="/painel/jobs">jobs</a></div>{{if .Empty}}<p class="muted">Nenhum job terminou nas últimas 24 horas.</p>{{else}}<svg class="lc" viewBox="0 0 600 170" role="img" aria-label="{{.Aria}}">{{template "lc-eixos" .}}{{range .Bars}}<g><title>{{.Title}}</title>{{if .DoneH}}<rect class="lb-ok" x="{{.X}}" y="{{.DoneY}}" width="{{.W}}" height="{{.DoneH}}"/>{{end}}{{if .FailH}}<rect class="lb-falha" x="{{.X}}" y="{{.FailY}}" width="{{.W}}" height="{{.FailH}}"/>{{end}}</g>{{end}}</svg>
<p class="lc-legenda"><span class="lb-ok">concluídos</span><span class="lb-falha">com falha (falhou, recusado ou expirado)</span></p>
<details><summary>Ver os números</summary><div class="tabela"><table><thead><tr><th>Hora</th><th class="num">Concluídos</th><th class="num">Com falha</th></tr></thead><tbody>{{range .Rows}}<tr><td>{{.Hour}}</td><td class="num">{{.Done}}</td><td class="num">{{.Failed}}</td></tr>{{end}}</tbody></table></div></details>{{end}}</section>{{end}}{{end}}
</div>{{end}}
`

const liveCSS = `
.aovivo-gauges{display:grid;grid-template-columns:repeat(5,minmax(0,1fr));gap:1rem;padding:.4rem 0}
.aovivo-recarga{margin:0}.perf-agora{grid-template-columns:repeat(3,minmax(0,1fr));max-width:760px;margin:0 auto .6rem}.aovivo-personalizar{margin:0 0 1rem}.aovivo-personalizar summary{display:inline-flex;align-items:center;min-height:2.25rem;padding:.35rem .9rem;border-radius:8px;font-size:.84rem;font-weight:600;cursor:pointer}.aovivo-personalizar form{position:static;width:auto;max-height:none;margin-top:.6rem;box-shadow:none}.aovivo-servidor{grid-template-columns:repeat(4,minmax(0,1fr))}
.aovivo-predios{display:grid;grid-template-columns:repeat(auto-fill,minmax(240px,1fr));gap:.9rem;margin-top:.6rem}
.aovivo-predio{border:1px solid var(--borda);border-radius:var(--raio);padding:.6rem .7rem;min-width:0}
.aovivo-predio h3{font-size:.95rem;margin:0 0 .3rem;overflow-wrap:anywhere}.aovivo-predio-g{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:.5rem}
.aovivo-kpis{grid-template-columns:repeat(4,minmax(0,1fr))}
.aovivo-grade{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:0 1.25rem}.aovivo-grade section{min-width:0}
svg.lc{width:100%;height:auto;max-height:250px;display:block;overflow:visible}
.lc .lc-grade{stroke:#eef0f3;stroke-width:1}.lc .lc-rot{font-size:11px;fill:var(--muted)}
.lc .lc-linha{fill:none;stroke-width:2.2;stroke-linejoin:round;stroke-linecap:round}
.lc .s1,.lc-legenda .s1::before{stroke:var(--azul);background:var(--azul)}.lc .s2,.lc-legenda .s2::before{stroke:var(--laranja);background:var(--laranja)}
.aovivo .dash-barras a span{min-width:0;overflow-wrap:anywhere}.aovivo .tabela td:first-child{overflow-wrap:anywhere;min-width:9rem}.aovivo .tabela td:not(:first-child){white-space:nowrap}.aovivo .dash-barras a strong{flex-shrink:0}
.dash-trilho .lt-ok{background:var(--verde-ok)}.dash-trilho .lt-atencao{background:var(--laranja)}.dash-trilho .lt-critico{background:var(--vermelho)}
.lc .lb-ok{fill:var(--verde-ok)}.lc .lb-falha{fill:var(--vermelho)}
.lc-legenda{display:flex;flex-wrap:wrap;gap:1rem;font-size:.8rem;color:var(--muted);margin:.4rem 0 0}
.lc-legenda span::before{content:"";display:inline-block;width:.75rem;height:.75rem;border-radius:2px;margin-right:.35rem;vertical-align:-1px}
.lc-legenda .lb-ok::before{background:var(--verde-ok)}.lc-legenda .lb-falha::before{background:var(--vermelho)}
body.tv main{padding:1.25rem 2rem}.aovivo-tv .gauge svg{max-width:300px}.aovivo-tv .g-valor{font-size:18px}.aovivo-tv .gauge figcaption{font-size:1.05rem}
@media(max-width:1000px){.aovivo-gauges{grid-template-columns:repeat(3,minmax(0,1fr))}.aovivo-kpis{grid-template-columns:repeat(2,minmax(0,1fr))}}
@media(max-width:700px){.aovivo-gauges{grid-template-columns:repeat(2,minmax(0,1fr))}.aovivo-grade{grid-template-columns:1fr}.lc .lc-rot{font-size:16px}.lc .lc-linha{stroke-width:3.5}}
`
