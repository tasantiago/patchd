package api

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/siem"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// A segurança dos dispositivos (docs/seguranca-dispositivos.md): o que o agente informa no
// check-in (cifra, firewall, antivírus, administradores...), julgado por internal/posture com a
// política da instituição. A página do parque (Proteção › Segurança dos dispositivos), a aba da
// máquina e o CSV leem a última coleta; o que muda vira um evento, para o histórico e os avisos.

// Parâmetros (Configuração › Parâmetros › Segurança dos dispositivos).
const (
	PostureOffKey    = "PATCHD_SEGURANCA_IGNORAR"
	PostureAdminsKey = "PATCHD_SEGURANCA_ADMINS"
	// PostureStartupKey: os itens de inicialização que são da instituição.
	PostureStartupKey = "PATCHD_SEGURANCA_INICIO"
)

const (
	posturePerPage    = 50
	postureEventsDays = 7
	// postureTouch: a mesma postura só regrava o "visto em" depois disso (o check-in é de hora
	// em hora, e quase sempre igual).
	postureTouch = 6 * time.Hour
	// postureStale: sem confirmação há mais que isso, a tela avisa que o dado é velho.
	postureStale = 7 * 24 * time.Hour
)

// posturePolicy: a política que vale agora. Valor inválido (só pelo .env: a tela confere) vale
// como vazio.
func (a *api) posturePolicy() posture.Policy {
	var p posture.Policy
	if a.params == nil {
		return p
	}
	p.Off, _ = posture.ParseOff(a.params.Value(PostureOffKey))
	p.Admins, _ = posture.ParseAdmins(a.params.Value(PostureAdminsKey))
	p.Startup, _ = posture.ParseStartup(a.params.Value(PostureStartupKey))
	p.Support = map[string]string{}
	for _, s := range supports {
		p.Support[s.os] = a.supportAccount(s)
	}
	return p
}

// postureMachine: o que o servidor sabe da máquina e entra no julgamento.
func postureMachine(os string, hw *protocol.Hardware) posture.Machine {
	m := posture.Machine{OS: os}
	if hw != nil {
		c := category(hw.Manufacturer, hw.Model, hw.ChassisType)
		m.Laptop, m.Virtual = laptopLike(c), c == "Virtual"
		if hw.Firmware != nil {
			m.SecureBoot, m.Legacy = hw.Firmware.SecureBoot, hw.Firmware.Mode == protocol.FirmwareLegacy
		}
	}
	return m
}

func equipMachine(e equip, os string) posture.Machine {
	return posture.Machine{OS: os, Laptop: laptopLike(e.Category), Virtual: e.Category == "Virtual", SecureBoot: e.FWSecureBoot,
		Legacy: e.FWMode == protocol.FirmwareLegacy}
}

// laptopLike: a máquina que sai do prédio.
func laptopLike(category string) bool { return category == "Notebook" || category == "Tablet" }

// savePosture grava a postura do check-in. É um extra: falha vai para o log e o check-in segue.
func (a *api) savePosture(ctx context.Context, id string, p protocol.Posture) {
	if p.CollectedAt.IsZero() || p.OS != "windows" && p.OS != "linux" && p.OS != "darwin" {
		return
	}
	fail := func(what string, err error) {
		a.logger.Error("segurança da máquina: "+what, "machine_id", id, "error", err, "request_id", RequestID(ctx))
	}
	p = p.Clip()
	now := a.now()
	old, had, err := a.store.Posture(ctx, id)
	if err != nil {
		fail("ler a anterior", err)
		return
	}
	p.Admins = posture.Recall(old.Data.Admins, p.Admins)
	if had && samePosture(old.Data, p) {
		if now.Sub(old.SeenAt) >= postureTouch {
			if err := a.store.TouchPosture(ctx, id, now); err != nil {
				fail("confirmar", err)
			}
		}
		return
	}
	inv, _, err := a.store.LatestInventory(ctx, id)
	if err != nil {
		fail("ler o inventário", err)
		return
	}
	results := posture.Evaluate(p, postureMachine(p.OS, inv.Hardware), a.posturePolicy())
	changes, known := posture.Update(old.Known, results)
	events := make([]store.PostureEvent, 0, len(changes))
	for _, c := range changes {
		// Quem já estava lá e só passou a ficar fora da lista (a política mudou) não é novo.
		c.Added = slices.DeleteFunc(c.Added, func(n string) bool {
			if c.Check == posture.Startup {
				return slices.ContainsFunc(old.Data.Startup, func(o protocol.PostureStartup) bool { return posture.StartupName(o) == n })
			}
			return posture.WasAdmin(old.Data.Admins, p.Admins, n)
		})
		detail := c.Detail
		if len(c.Added) > 0 && c.Check != posture.Guesses {
			detail = "novo administrador: " + strings.Join(c.Added, ", ")
			if c.Check == posture.Startup {
				detail = "novo: " + strings.Join(posture.StartupWhy(p, c.Added), ", ")
			}
		}
		events = append(events, store.PostureEvent{At: now, Check: c.Check, From: c.From, To: c.To, Worse: c.Worse(), Detail: texto.Clip(detail, 500)})
		if c.Worse() {
			a.logger.Warn("segurança da máquina piorou", "machine_id", id, "conferencia", c.Check, "de", c.From, "para", c.To, "detalhe", detail)
		}
	}
	if err := a.store.SavePosture(ctx, store.MachinePosture{MachineID: id, Data: p, Known: known, ChangedAt: now, SeenAt: now}, events); err != nil {
		fail("gravar", err)
		return
	}
	for _, e := range events {
		a.security(ctx, store.SecurityEvent{Action: siem.PostureAction(e.Check, e.Worse), MachineID: id, Target: inv.OS.Hostname, Detail: cmp.Or(e.Detail, e.To.Label())})
	}
}

// samePosture: os mesmos fatos (a hora da coleta e as falhas de leitura não contam).
func samePosture(a, b protocol.Posture) bool {
	a.CollectedAt, b.CollectedAt = time.Time{}, time.Time{}
	a.Errors, b.Errors = nil, nil
	x, err1 := json.Marshal(a)
	y, err2 := json.Marshal(b)
	return err1 == nil && err2 == nil && bytes.Equal(x, y)
}

// --- O parque -------------------------------------------------------------------------

// postureCache guarda as posturas do parque por alguns segundos (como a lista do Inventário).
type postureCache struct {
	mu   sync.Mutex
	rows []store.MachinePosture
	at   time.Time
}

func (a *api) postures(ctx context.Context) ([]store.MachinePosture, error) {
	c, ttl := &a.postureRows, a.invList.ttl
	if ttl <= 0 {
		return a.store.Postures(ctx)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if now := a.now(); !c.at.IsZero() && !now.Before(c.at) && now.Sub(c.at) < ttl {
		return c.rows, nil
	}
	qctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	rows, err := a.store.Postures(qctx)
	if err != nil {
		return nil, err
	}
	c.rows, c.at = rows, a.now()
	return rows, nil
}

// postureRow: uma máquina com a avaliação dela. Has falso: o agente ainda não informou.
type postureRow struct {
	E        equip
	Has      bool
	Results  []posture.Result
	Worst    posture.Level
	Bad, Att int
	SeenAt   time.Time
}

// fleetPosture avalia o parque inteiro, com a política de agora.
func (a *api) fleetPosture(ctx context.Context) ([]postureRow, error) {
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	all := buildEquip(rows, a.now())
	if assets, err := a.assetMap(ctx); err == nil {
		withAssets(all, assets)
	}
	list, err := a.postures(ctx)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]store.MachinePosture, len(list))
	for _, p := range list {
		byID[p.MachineID] = p
	}
	pol := a.posturePolicy()
	out := make([]postureRow, 0, len(all))
	for _, e := range all {
		r := postureRow{E: e, Worst: posture.Unknown}
		if p, ok := byID[e.ID]; ok {
			r.Has, r.SeenAt = true, p.SeenAt
			r.Results = posture.Evaluate(p.Data, equipMachine(e, p.Data.OS), pol)
			r.Worst = posture.Worst(r.Results)
			n := posture.Count(r.Results)
			r.Bad, r.Att = n[posture.Bad], n[posture.Warn]
		}
		out = append(out, r)
	}
	return out, nil
}

// result: o resultado de uma conferência na linha.
func (r postureRow) result(id string) (posture.Result, bool) {
	i := slices.IndexFunc(r.Results, func(x posture.Result) bool { return x.Check.ID == id })
	if i < 0 {
		return posture.Result{}, false
	}
	return r.Results[i], true
}

type postureQuery struct {
	Check, Level, Q string
	Page            int
}

func parsePostureQuery(v url.Values) postureQuery {
	q := postureQuery{Q: texto.Clip(strings.TrimSpace(v.Get("q")), maxSearchLen), Page: 1}
	if _, ok := posture.ByID(v.Get("item")); ok {
		q.Check = v.Get("item")
	}
	if l := posture.Level(v.Get("nivel")); l == posture.Bad || l == posture.Warn || l == posture.OK || l == posture.Unknown {
		q.Level = string(l)
	}
	if n, _ := strconv.Atoi(v.Get("pagina")); n > 1 {
		q.Page = n
	}
	return q
}

func (q postureQuery) values() url.Values {
	v := url.Values{}
	for k, s := range map[string]string{"item": q.Check, "nivel": q.Level, "q": q.Q} {
		if s != "" {
			v.Set(k, s)
		}
	}
	return v
}

func (q postureQuery) href(path string) string {
	v := q.values()
	if q.Page > 1 {
		v.Set("pagina", strconv.Itoa(q.Page))
	}
	if len(v) == 0 {
		return path
	}
	return path + "?" + v.Encode()
}

// filter: as linhas do filtro, as piores primeiro. Sem filtro nenhum, só as com problema.
func (q postureQuery) filter(all []postureRow) []postureRow {
	needle := foldText(q.Q)
	out := []postureRow{}
	for _, r := range all {
		level := r.Worst
		if q.Check != "" {
			x, ok := r.result(q.Check)
			if !ok {
				continue // não se aplica, ou o agente não informou
			}
			level = x.Level
		}
		switch {
		case q.Level != "" && string(level) != q.Level:
			continue
		case q.Level == "" && needle == "" && level != posture.Bad && level != posture.Warn:
			continue
		}
		if needle != "" && !slices.ContainsFunc(r.E.texts("todos"), func(s string) bool { return strings.Contains(foldText(s), needle) }) {
			continue
		}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b postureRow) int {
		return cmp.Or(cmp.Compare(a.Worst.Rank(), b.Worst.Rank()), cmp.Compare(b.Bad, a.Bad), cmp.Compare(b.Att, a.Att),
			cmp.Compare(strings.ToLower(a.E.Name), strings.ToLower(b.E.Name)))
	})
	return out
}

type postureCheckRow struct {
	Check                     posture.Check
	Bad, Warn, OK, Unknown    int
	BadHref, WarnHref, OKHref string
	UnknownHref               string
	Pct                       int // em ordem, do que se sabe
	Delta, DeltaClass         string
	Active                    bool
}

type postureListRow struct {
	ID, Name, Local, User, OS string
	Worst                     posture.Level
	WorstLabel                string
	Problems                  []postureIssue
	More                      int
	Stale                     string
}

type postureIssue struct {
	Level         posture.Level
	Label, Detail string
}

type postureKPI struct {
	Label, Sub, Href, Class string
	N                       int
	Active                  bool
}

type postureEventRow struct {
	When, ID, Name, Label, From, To, Detail string
	Level                                   posture.Level
	Worse                                   bool
}

type posturePageView struct {
	pageBase
	KPIs       []postureKPI
	Checks     []postureCheckRow
	Off        []string
	Rows       []postureListRow
	Found      int
	Range      string
	Prev, Next string
	Q          postureQuery
	Filter     string
	CSV        string
	Events     []postureEventRow
	EventDays  int
	AdminsSet  bool
	NoAgent    int // máquinas cujo agente ainda não informa
	Total      int
	Known      int
	Trend      *postureTrend
	Isolated   []isolatedRow  // docs/isolar.md
	Baits      []baitRow      // docs/isca.md
	Temps      []tempAdminRow // docs/admin-temporario.md
}

// posturePage: GET /painel/seguranca.
func (a *api) posturePage(w http.ResponseWriter, r *http.Request) {
	v := posturePageView{pageBase: a.base(r, "Segurança dos dispositivos", "seguranca"), Q: parsePostureQuery(r.URL.Query()), EventDays: postureEventsDays}
	all, err := a.fleetPosture(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "avaliar a segurança do parque", err)
		return
	}
	const path = "/painel/seguranca"
	pol := a.posturePolicy()
	v.AdminsSet = len(pol.Admins) > 0
	for _, id := range pol.Off {
		if c, ok := posture.ByID(id); ok {
			v.Off = append(v.Off, c.Label)
		}
	}
	names := map[string]string{}
	count := map[posture.Level]int{}
	per := map[string]map[posture.Level]int{}
	for _, m := range all {
		names[m.E.ID] = m.E.Name
		if !m.Has {
			v.NoAgent++
			continue
		}
		v.Known++
		count[m.Worst]++
		for _, x := range m.Results {
			if per[x.Check.ID] == nil {
				per[x.Check.ID] = map[posture.Level]int{}
			}
			per[x.Check.ID][x.Level]++
		}
	}
	v.Total = len(all)
	if v.Baits, err = a.baitRows(r.Context(), "", names); err != nil {
		a.internalError(w, r, "ler as iscas mexidas", err)
		return
	}
	if v.Temps, err = a.tempAdminsNow(r.Context(), names); err != nil {
		a.internalError(w, r, "ler os administradores por tempo limitado", err)
		return
	}
	if v.Isolated, err = a.isolatedNow(r.Context(), names); err != nil {
		a.internalError(w, r, "ler os computadores isolados", err)
		return
	}
	kpi := func(label, sub, class string, l posture.Level, n int) {
		v.KPIs = append(v.KPIs, postureKPI{Label: label, Sub: sub, Class: class, N: n, Href: postureQuery{Level: string(l)}.href(path),
			Active: v.Q.Check == "" && v.Q.Level == string(l)})
	}
	kpi("Com problema grave", "o computador está exposto", "v-vermelho", posture.Bad, count[posture.Bad])
	kpi("Com ponto de atenção", "vale corrigir", "v-laranja", posture.Warn, count[posture.Warn])
	kpi("Em ordem", "tudo que se conferiu", "v-verde", posture.OK, count[posture.OK])
	if v.Trend, err = a.postureTrend(r.Context(), all); err != nil {
		a.internalError(w, r, "ler a evolução da segurança", err)
		return
	}
	for _, c := range posture.Checks {
		n := per[c.ID]
		if n == nil {
			continue
		}
		href := func(l posture.Level) string { return postureQuery{Check: c.ID, Level: string(l)}.href(path) }
		row := postureCheckRow{Check: c, Bad: n[posture.Bad], Warn: n[posture.Warn], OK: n[posture.OK], Unknown: n[posture.Unknown], Active: v.Q.Check == c.ID,
			BadHref: href(posture.Bad), WarnHref: href(posture.Warn), OKHref: href(posture.OK), UnknownHref: href(posture.Unknown)}
		if sum := row.Bad + row.Warn + row.OK; sum > 0 {
			row.Pct = row.OK * 100 / sum
		}
		if v.Trend != nil {
			row.Delta, row.DeltaClass = deltaText(v.Trend.First[c.ID], row.Bad+row.Warn)
		}
		v.Checks = append(v.Checks, row)
	}
	slices.SortStableFunc(v.Checks, func(a, b postureCheckRow) int {
		return cmp.Or(cmp.Compare(b.Bad, a.Bad), cmp.Compare(b.Warn, a.Warn))
	})

	found := v.Q.filter(all)
	v.Found = len(found)
	pages := max(1, (len(found)+posturePerPage-1)/posturePerPage)
	v.Q.Page = min(v.Q.Page, pages)
	from, to := (v.Q.Page-1)*posturePerPage, min(v.Q.Page*posturePerPage, len(found))
	for _, m := range found[from:to] {
		v.Rows = append(v.Rows, a.postureListRow(m, v.Q.Check))
	}
	if len(found) > 0 {
		v.Range = fmt.Sprintf("%d–%d de %d", from+1, to, len(found))
	}
	link := func(p int) string { q := v.Q; q.Page = p; return q.href(path) }
	if v.Q.Page > 1 {
		v.Prev = link(v.Q.Page - 1)
	}
	if v.Q.Page < pages {
		v.Next = link(v.Q.Page + 1)
	}
	v.CSV = postureQuery{Check: v.Q.Check, Level: v.Q.Level, Q: v.Q.Q}.href(path + ".csv")
	v.Filter = v.Q.text()

	ev, err := a.store.PostureEvents(r.Context(), store.PostureEventFilter{Since: a.now().Add(-postureEventsDays * 24 * time.Hour), Worse: true, Limit: 30})
	if err != nil {
		a.internalError(w, r, "ler as mudanças de segurança", err)
		return
	}
	for _, e := range ev {
		v.Events = append(v.Events, a.postureEventRow(e, names[e.MachineID]))
	}
	a.render(w, r, http.StatusOK, "seguranca-dispositivos", v)
}

// text: o filtro em palavras, para o título da lista.
func (q postureQuery) text() string {
	var parts []string
	if c, ok := posture.ByID(q.Check); ok {
		parts = append(parts, c.Label)
	}
	switch posture.Level(q.Level) {
	case "":
		if q.Q == "" {
			parts = append(parts, "com problema")
		}
	default:
		parts = append(parts, posture.Level(q.Level).Label())
	}
	if q.Q != "" {
		parts = append(parts, "“"+q.Q+"”")
	}
	return strings.Join(parts, " · ")
}

func (a *api) postureEventRow(e store.PostureEvent, name string) postureEventRow {
	label := e.Check
	if c, ok := posture.ByID(e.Check); ok {
		label = c.Label
	}
	if name == "" {
		name = short(e.MachineID)
	}
	return postureEventRow{When: a.stamp(e.At), ID: e.MachineID, Name: name, Label: label, From: e.From.Label(), To: e.To.Label(), Level: e.To,
		Worse: e.Worse, Detail: e.Detail}
}

const postureIssuesShown = 4

func (a *api) postureListRow(m postureRow, only string) postureListRow {
	r := postureListRow{ID: m.E.ID, Name: m.E.Name, Local: m.E.localText(), OS: m.E.OS, Worst: m.Worst, WorstLabel: m.Worst.Label()}
	if r.Name == "" {
		r.Name = short(m.E.ID)
	}
	if len(m.E.Users) > 0 {
		r.User = cmp.Or(m.E.Users[0].DisplayName, m.E.Users[0].Account)
	}
	if !m.Has {
		return r
	}
	if age := a.now().Sub(m.SeenAt); age > postureStale {
		r.Stale = ago(age)
	}
	for _, x := range posture.Sorted(m.Results) {
		if only != "" && x.Check.ID != only || only == "" && x.Level != posture.Bad && x.Level != posture.Warn {
			continue
		}
		if len(r.Problems) == postureIssuesShown {
			r.More++
			continue
		}
		r.Problems = append(r.Problems, postureIssue{Level: x.Level, Label: x.Check.Label, Detail: x.Detail})
	}
	return r
}

// postureCSV: GET /painel/seguranca.csv, com o mesmo filtro da tela: uma coluna por conferência.
func (a *api) postureCSV(w http.ResponseWriter, r *http.Request) {
	all, err := a.fleetPosture(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "avaliar a segurança do parque", err)
		return
	}
	header := []string{"id", "computador", "sistema", "categoria", "local", "usuario", "situacao", "graves", "atencao", "visto_em_utc"}
	for _, c := range posture.Checks {
		header = append(header, strings.ReplaceAll(c.ID, "-", "_"))
	}
	found := parsePostureQuery(r.URL.Query()).filter(all)
	data := make([][]string, 0, len(found))
	for _, m := range found {
		l := a.postureListRow(m, "")
		row := []string{l.ID, l.Name, l.OS, m.E.Category, l.Local, l.User, l.WorstLabel, strconv.Itoa(m.Bad), strconv.Itoa(m.Att), export.When(m.SeenAt)}
		for _, c := range posture.Checks {
			cell := ""
			if x, ok := m.result(c.ID); ok {
				cell = x.Level.Label()
				if x.Detail != "" {
					cell += ": " + x.Detail
				}
			}
			row = append(row, cell)
		}
		data = append(data, row)
	}
	a.sendCSV(w, r, "patchd-seguranca-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}

// --- A máquina ------------------------------------------------------------------------

type postureTab struct {
	ID         string
	Admin      bool
	Has        bool
	Seen       string
	Stale      bool
	Problems   []posture.Result
	Good       []posture.Result
	Unknown    []posture.Result
	Tables     []diagTable
	Errors     []string
	Events     []postureEventRow
	Summary    string
	Level      posture.Level
	Fixes      quickFixView
	FixOf      map[string]jobs.QuickFix // pela conferência que a correção fecha
	Refresh    bool
	Isolation  isolationView  // docs/isolar.md
	Baits      []baitRow      // docs/isca.md
	PenDrives  []penDriveRow  // docs/pen-drives.md
	LocalAdmin localAdminView // docs/admin-local.md
	FileVault  fileVaultView  // docs/filevault.md
	Ready      macReadyView   // docs/macos.md: o que falta para cuidar deste Mac de longe
	TempAdmin  tempAdminView  // docs/admin-temporario.md
	Asks       []sensorOption // perguntas para investigar esta máquina (só o admin)
}

// machineAsks: as perguntas em lista que o agente da máquina responde.
func (a *api) machineAsks(ctx context.Context, id string) ([]sensorOption, error) {
	if a.jobKey == nil {
		return nil, nil
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return nil, err
	}
	var out []sensorOption
	for _, o := range []sensorOption{{Value: jobs.SensorAutostart, Label: "O que inicia sozinho", Hint: "onde um golpe se instala para voltar depois do reinício"},
		{Value: jobs.SensorExtensions, Label: "Extensões dos navegadores", Hint: "de todas as contas, com o que cada uma pode ler"},
		{Value: jobs.SensorShares, Label: "Pastas compartilhadas", Hint: "e quem alcança cada uma"},
		{Value: jobs.SensorCerts, Label: "Certificados digitais", Hint: "de quem está conectado e do computador, com a validade"}} {
		if slices.Contains(caps, jobs.SensorCapability(o.Value)) {
			out = append(out, o)
		}
	}
	return out, nil
}

// postureTabView monta a aba Segurança da máquina.
func (a *api) postureTabView(ctx context.Context, id string, admin bool) (postureTab, error) {
	v := postureTab{ID: id, Admin: admin}
	if admin {
		var err error
		if v.Asks, err = a.machineAsks(ctx, id); err != nil {
			return v, err
		}
	}
	p, ok, err := a.store.Posture(ctx, id)
	if err != nil || !ok {
		return v, err
	}
	js, err := a.store.Jobs(ctx, id, openJobsScan)
	if err != nil {
		return v, err
	}
	if v.Fixes, v.Refresh, err = a.quickFixView(ctx, id, admin, true, js); err != nil {
		return v, err
	}
	v.FixOf = map[string]jobs.QuickFix{}
	if v.Fixes.Waiting == "" {
		for _, q := range v.Fixes.List {
			v.FixOf[q.Check] = q
		}
	}
	inv, _, err := a.store.LatestInventory(ctx, id)
	if err != nil {
		return v, err
	}
	pol := a.posturePolicy()
	results := posture.Evaluate(p.Data, postureMachine(p.Data.OS, inv.Hardware), pol)
	for _, r := range posture.Sorted(results) {
		switch r.Level {
		case posture.Bad, posture.Warn:
			v.Problems = append(v.Problems, r)
		case posture.Unknown:
			v.Unknown = append(v.Unknown, r)
		default:
			v.Good = append(v.Good, r)
		}
	}
	age := a.now().Sub(p.SeenAt)
	v.Has, v.Seen, v.Stale, v.Errors, v.Level = true, ago(age), age > postureStale, p.Data.Errors, posture.Worst(results)
	v.Summary = postureSummary(results)
	v.Tables = postureTables(p.Data, pol)
	ev, err := a.store.PostureEvents(ctx, store.PostureEventFilter{MachineID: id, Limit: 30})
	if err != nil {
		return v, err
	}
	for _, e := range ev {
		v.Events = append(v.Events, a.postureEventRow(e, ""))
	}
	return v, nil
}

// postureSummary: a frase do topo.
func postureSummary(list []posture.Result) string {
	n := posture.Count(list)
	var parts []string
	if k := n[posture.Bad]; k == 1 {
		parts = append(parts, "1 problema grave")
	} else if k > 1 {
		parts = append(parts, fmt.Sprintf("%d problemas graves", k))
	}
	if k := n[posture.Warn]; k == 1 {
		parts = append(parts, "1 ponto de atenção")
	} else if k > 1 {
		parts = append(parts, fmt.Sprintf("%d pontos de atenção", k))
	}
	if len(parts) == 0 {
		return "tudo o que se conferiu está em ordem"
	}
	return strings.Join(parts, " e ")
}

func postureTables(p protocol.Posture, pol posture.Policy) []diagTable {
	var out []diagTable
	if len(p.Admins) > 0 {
		t := diagTable{Title: "Administradores deste computador", Note: "o grupo local de administradores", Head: []string{"Nome", "Tipo", "Situação"}}
		unexpected := posture.Unexpected(p, pol)
		for _, m := range p.Admins {
			kind, state := "conta", "esperado"
			if m.Group {
				kind = "grupo"
			}
			if m.Builtin {
				kind += " de fábrica"
			}
			if m.Disabled {
				state = "conta desligada"
			} else if slices.Contains(unexpected, m.Name) {
				state = "fora do esperado"
			}
			if _, none := posture.Nameless(m.Name); none {
				kind, state = "—", "o Windows não soube o nome"
			}
			if m.Stale {
				t.Note = "o grupo local de administradores. Na última leitura, este computador não conseguiu perguntar ao domínio quem são: os nomes do domínio são os da anterior. Se isso não passar, confira a rede e a relação de confiança em Diagnóstico"
			}
			t.Rows = append(t.Rows, []string{m.Name, kind, state})
		}
		out = append(out, t)
	}
	if len(p.Startup) > 0 {
		t := diagTable{Title: "O que inicia sozinho e parece suspeito", Note: "a lista completa: Investigar › O que inicia sozinho", Head: []string{"Item", "Onde está", "Por que", "O que roda", "Situação"}}
		odd := posture.SuspectStartup(p, pol)
		for _, x := range p.Startup {
			state, name := "esperado", x.Name
			if slices.Contains(odd, x) {
				state = "fora do esperado"
			}
			if x.User != "" {
				name += " (" + x.User + ")"
			}
			t.Rows = append(t.Rows, []string{name, x.Source, x.Why, x.Where, state})
		}
		out = append(out, t)
	}
	if len(p.Guesses) > 0 {
		t := diagTable{Title: "De onde vieram as senhas erradas", Note: "nas 24 h antes da última conferência", Head: []string{"Origem", "Situação"}}
		for _, g := range p.Guesses {
			t.Rows = append(t.Rows, []string{cmp.Or(g.From, "este computador"), posture.GuessText(g)})
		}
		out = append(out, t)
	}
	if len(p.Volumes) > 0 {
		t := diagTable{Title: "Discos", Head: []string{"Volume", "Cifra", "Detalhe"}}
		for _, x := range p.Volumes {
			enc := "não informada"
			if x.Encrypted != nil {
				enc = map[bool]string{true: "cifrado", false: "sem cifra"}[*x.Encrypted]
			}
			t.Rows = append(t.Rows, []string{x.Mount, enc, dash(x.Detail)})
		}
		out = append(out, t)
	}
	if len(p.Antivirus) > 0 {
		t := diagTable{Title: "Antivírus", Head: []string{"Produto", "Proteção", "Assinaturas"}}
		for _, x := range p.Antivirus {
			on, sig := "não informada", "não informadas"
			if x.Active != nil {
				on = map[bool]string{true: "ligada", false: "desligada"}[*x.Active]
			}
			switch {
			case x.AgeDays != nil:
				sig = fmt.Sprintf("de %d dia(s) atrás", *x.AgeDays)
			case x.Updated != nil:
				sig = map[bool]string{true: "em dia", false: "vencidas"}[*x.Updated]
			}
			t.Rows = append(t.Rows, []string{x.Name, on, sig})
		}
		out = append(out, t)
	}
	var extra [][]string
	yes := func(label string, v *bool) {
		if v != nil {
			extra = append(extra, []string{label, map[bool]string{true: "sim", false: "não"}[*v]})
		}
	}
	yes("Senha do administrador local gerida (LAPS)", p.LAPS)
	yes("LSASS protegido (RunAsPPL)", p.LSA)
	yes("Área de Trabalho Remota ligada", p.RDP)
	yes("SSH ligado", p.SSH)
	yes("SSH aceita senha", p.SSHPassword)
	if len(extra) > 0 {
		out = append(out, diagTable{Title: "Outros fatos", Note: "não contam como problema sozinhos", Head: []string{"Item", "Valor"}, Rows: extra})
	}
	return out
}

// --- Tela -----------------------------------------------------------------------------

const postureCSS = `
.achados li.grave{border-left-color:var(--vermelho);background:#fdf2f2}.achados li.sem_dado{border-left-color:#c4cad3}
.nivel-pill{display:inline-block;padding:.08rem .5rem;border-radius:999px;font-size:.74rem;font-weight:600;white-space:nowrap;background:#f1f3f5;color:#4b5563}
.nivel-pill.grave{background:#fbe9e9;color:#a12424}.nivel-pill.atencao{background:#fff4dc;color:#8a5a00}.nivel-pill.ok{background:#e7f6ec;color:#16692f}
.lc .sg{stroke:var(--vermelho)}.lc-legenda .sg::before{background:var(--vermelho)}.seg-itens{list-style:none;margin:0;padding:0}.seg-itens li{margin:0 0 .25rem;overflow-wrap:anywhere}.seg-itens .nivel-pill{margin-right:.35rem}
td.seg-item{min-width:15rem}td.seg-item small{display:block;color:var(--muted)}tr.seg-ativo td{background:#f2f7fd}
.fv-botoes{display:flex;flex-wrap:wrap;gap:.5rem;margin:0 0 1rem}
.seg-busca{display:flex;flex-wrap:wrap;gap:.5rem;margin:0 0 1rem}.seg-busca input[type=search]{flex:1 1 14rem;min-width:0}
`

func init() {
	template.Must(pages.New("seguranca-dispositivos").Parse(`{{template "topo" .}}
<h1>{{.Title}}</h1>
<p class="muted">O que protege o computador de cada pessoa além das atualizações: disco cifrado, firewall, antivírus, quem é administrador, acesso remoto. O agente lê e o patchd julga; não muda o compliance nem o Shield.</p>
{{template "iscas" .Baits}}{{template "isolados" .Isolated}}{{template "admins-agora" .Temps}}
{{if .Known}}<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{if .N}}{{.Class}}{{else}}v-zero{{end}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}
<li><span class="kpi"><span class="kpi-rot">Ainda sem informação</span><span class="kpi-val {{if .NoAgent}}v-cinza{{else}}v-zero{{end}}">{{.NoAgent}}</span><span class="kpi-sub">de {{.Total}}: atualize o agente</span></span></li></ul>
{{with .Trend}}<div class="card" id="evolucao"><div class="card-cab"><h2>{{.Chart.Title}}</h2><span class="muted">{{.Text}}</span></div>{{with .Chart}}<svg class="lc" viewBox="0 0 600 170" role="img" aria-label="{{.Aria}}">{{template "lc-eixos" .}}{{range .Series}}<path class="lc-linha {{.Class}}" d="{{.Path}}"/>{{end}}</svg><p class="lc-legenda">{{range .Series}}<span class="{{.Class}}">{{.Name}}: <strong>{{.Last}}</strong></span>{{end}}</p>{{end}}</div>{{end}}
<div class="card"><div class="card-cab"><h2>Por conferência</h2><span class="muted">clique num número para ver quem são{{if .Off}} · desligadas nos Parâmetros: {{range $i, $o := .Off}}{{if $i}}, {{end}}{{$o}}{{end}}{{end}}</span></div>
<div class="tabela"><table><thead><tr><th>Conferência</th><th>Graves</th><th>Atenção</th>{{with .Trend}}<th>Desde {{.Since}}</th>{{end}}<th>Em ordem</th><th>Sem informação</th><th>Em ordem, do que se sabe</th></tr></thead><tbody>
{{range .Checks}}<tr{{if .Active}} class="seg-ativo"{{end}}><td class="seg-item"><b>{{.Check.Label}}</b><small>{{.Check.Why}}</small></td>
<td class="num">{{if .Bad}}<a class="v-vermelho" href="{{.BadHref}}">{{.Bad}}</a>{{else}}<span class="v-zero">0</span>{{end}}</td>
<td class="num">{{if .Warn}}<a class="v-laranja" href="{{.WarnHref}}">{{.Warn}}</a>{{else}}<span class="v-zero">0</span>{{end}}</td>
{{if .Delta}}<td class="num"><span class="{{.DeltaClass}}" title="com problema, grave ou de atenção">{{.Delta}}</span></td>{{end}}<td class="num">{{if .OK}}<a href="{{.OKHref}}">{{.OK}}</a>{{else}}<span class="v-zero">0</span>{{end}}</td>
<td class="num">{{if .Unknown}}<a class="v-cinza" href="{{.UnknownHref}}">{{.Unknown}}</a>{{else}}<span class="v-zero">0</span>{{end}}</td>
<td>{{if or .Bad .Warn .OK}}<span class="barra" role="img" aria-label="{{.Pct}}% em ordem"><span class="w{{.Pct}}"></span></span> {{.Pct}}%{{else}}—{{end}}</td></tr>{{end}}</tbody></table></div></div>
<div class="card" id="lista"><div class="card-cab"><h2>Computadores · {{.Filter}} <span class="muted">({{.Found}})</span></h2><span class="grupo-btn">{{if or .Q.Check .Q.Level .Q.Q}}<a class="btn" href="/painel/seguranca">Limpar filtro</a>{{end}}<a class="btn" href="{{.CSV}}">CSV</a></span></div>
<form class="seg-busca" method="get" action="/painel/seguranca">{{if .Q.Check}}<input type="hidden" name="item" value="{{.Q.Check}}">{{end}}{{if .Q.Level}}<input type="hidden" name="nivel" value="{{.Q.Level}}">{{end}}<input type="search" name="q" value="{{.Q.Q}}" maxlength="100" placeholder="nome, IP, usuário, local" aria-label="buscar na lista"><button class="sec" type="submit">Buscar</button></form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Usuário</th><th>Local</th><th>Situação</th><th>O que foi encontrado</th></tr></thead><tbody>
{{range .Rows}}<tr><td><a href="/painel/maquinas/{{.ID}}?aba=seguranca">{{.Name}}</a><br><small class="muted">{{.OS}}</small></td><td>{{if .User}}{{.User}}{{else}}—{{end}}</td><td>{{if .Local}}{{.Local}}{{else}}—{{end}}</td>
<td><span class="nivel-pill {{.Worst}}">{{.WorstLabel}}</span>{{if .Stale}}<br><small class="muted">visto {{.Stale}}</small>{{end}}</td>
<td><ul class="seg-itens">{{range .Problems}}<li><span class="nivel-pill {{.Level}}">{{.Label}}</span>{{.Detail}}</li>{{end}}{{if .More}}<li class="muted">e mais {{.More}}</li>{{end}}</ul></td></tr>{{end}}</tbody></table></div>
<p class="paginas"><span class="muted">{{.Range}}</span>{{if .Prev}} <a class="btn sec" href="{{.Prev}}#lista">Anterior</a>{{end}}{{if .Next}} <a class="btn sec" href="{{.Next}}#lista">Próxima</a>{{end}}</p>
{{else}}<p class="vazio"><strong>Nenhum computador aqui</strong>Nada no filtro escolhido.</p>{{end}}</div>
<div class="card"><div class="card-cab"><h2>Pioraram nos últimos {{.EventDays}} dias</h2><span class="muted">proteção que caiu ou administrador novo</span></div>
{{if .Events}}<div class="tabela"><table><thead><tr><th>Quando</th><th>Computador</th><th>Conferência</th><th>Mudou para</th><th>Detalhe</th></tr></thead><tbody>
{{range .Events}}<tr><td class="nowrap">{{.When}}</td><td><a href="/painel/maquinas/{{.ID}}?aba=seguranca">{{.Name}}</a></td><td>{{.Label}}</td><td><span class="nivel-pill {{.Level}}">{{.To}}</span></td><td>{{.Detail}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="muted">Nenhuma máquina piorou.</p>{{end}}</div>
{{if not .AdminsSet}}<p class="muted">Sem a lista de administradores esperados, toda conta de pessoa no grupo local aparece como atenção.{{if .Admin}} Informe os grupos e contas da TI em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros › Segurança dos dispositivos</a>.{{end}}</p>{{end}}
{{else}}<p class="vazio"><strong>Nenhuma máquina informou ainda</strong>A coleta vem com o agente novo. Publique e atualize os agentes; os dados chegam no primeiro check-in.</p>{{end}}
{{template "fim" .}}`))

	template.Must(pages.New("seguranca-aba").Parse(`{{define "seguranca-aba"}}
<div class="card" id="seguranca"><div class="card-cab"><h2>Segurança do dispositivo</h2>{{if .Has}}<span class="muted">conferida {{.Seen}}</span>{{end}}</div>
{{if .Has}}<p class="diag-topo"><span class="diag-resumo nivel-{{if eq .Level "grave"}}erro{{else}}{{.Level}}{{end}}">{{.Summary}}</span></p>{{if .Stale}}<p class="aviso atencao">A máquina não confirma estes dados há mais de 7 dias.</p>{{end}}
{{else}}<p class="muted">O agente desta máquina ainda não informa a segurança. Atualize o agente; os dados chegam no primeiro check-in.</p>{{end}}</div>
{{template "cuidar-de-longe" .Ready}}{{template "iscas" .Baits}}{{template "isolar" .Isolation}}
{{if .Fixes.Waiting}}<p class="aviso ok" role="status">{{.Fixes.Waiting}}. Esperando a máquina.</p>{{end}}
{{if .Fixes.Last}}<p class="aviso {{.Fixes.Level}}">{{.Fixes.Last}}</p>{{end}}
{{if .Problems}}<div class="card"><div class="card-cab"><h2>O que corrigir</h2></div><ul class="achados">{{range .Problems}}<li class="{{.Level}}"><span class="nivel-pill {{.Level}}">{{.Level.Label}}</span> <b>{{.Check.Label}}</b>{{if .Detail}}: {{.Detail}}{{end}}<br><span class="muted">{{.Check.Why}}</span><span class="faz">{{.Check.How}}</span>{{with index $.FixOf .Check.ID}}{{if .ID}}<form class="corrigir" method="post" action="/painel/maquinas/{{$.ID}}/corrigir"><input type="hidden" name="correcao" value="{{.ID}}"><button class="sec" type="submit">{{.Label}}</button>{{if .Effect}} <small class="muted">{{.Effect}}</small>{{end}}</form>{{end}}{{end}}</li>{{end}}</ul></div>{{end}}
{{template "filevault" .FileVault}}
{{template "admin-tempo" .TempAdmin}}
{{template "admin-local" .LocalAdmin}}
{{template "pen-drives-aba" .PenDrives}}
{{if .Asks}}<div class="card" id="investigar"><div class="card-cab"><h2>Investigar</h2><span class="muted">o agente só lê; a resposta abre em Perguntas ao parque</span></div><ul class="correcoes">{{range .Asks}}<li><form method="post" action="/painel/perguntas"><input type="hidden" name="sensor" value="{{.Value}}"><input type="hidden" name="arg" value=""><input type="hidden" name="alvo" value="maquina:{{$.ID}}"><button class="sec" type="submit">{{.Label}}</button></form><span>{{.Hint}}</span></li>{{end}}</ul></div>{{end}}
{{if .Good}}<div class="card"><div class="card-cab"><h2>Em ordem</h2></div><ul class="achados bons">{{range .Good}}<li class="ok"><b>{{.Check.Label}}</b>{{if .Detail}}<br><span class="muted">{{.Detail}}</span>{{end}}</li>{{end}}</ul></div>{{end}}
{{if .Unknown}}<div class="card"><div class="card-cab"><h2>Sem informação</h2><span class="muted">não quer dizer que esteja em ordem</span></div><ul class="achados bons">{{range .Unknown}}<li class="sem_dado"><b>{{.Check.Label}}</b>{{if .Detail}}<br><span class="muted">{{.Detail}}</span>{{end}}</li>{{end}}</ul></div>{{end}}
{{range .Tables}}<div class="card"><div class="card-cab"><h2>{{.Title}}</h2>{{if .Note}}<span class="muted">{{.Note}}</span>{{end}}</div><div class="tabela"><table><thead><tr>{{range .Head}}<th>{{.}}</th>{{end}}</tr></thead><tbody>{{range .Rows}}<tr>{{range .}}<td>{{.}}</td>{{end}}</tr>{{end}}</tbody></table></div></div>{{end}}
{{if .Events}}<div class="card"><div class="card-cab"><h2>O que mudou</h2></div><div class="tabela"><table><thead><tr><th>Quando</th><th>Conferência</th><th>De</th><th>Para</th><th>Detalhe</th></tr></thead><tbody>{{range .Events}}<tr><td class="nowrap">{{.When}}</td><td>{{.Label}}</td><td>{{.From}}</td><td><span class="nivel-pill {{.Level}}">{{.To}}</span></td><td>{{.Detail}}</td></tr>{{end}}</tbody></table></div></div>{{end}}
{{if .Errors}}<div class="card"><div class="card-cab"><h2>O que o agente não conseguiu ler</h2></div><ul class="motivos">{{range .Errors}}<li>{{.}}</li>{{end}}</ul></div>{{end}}
{{end}}`))
}
