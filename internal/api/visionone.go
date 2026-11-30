package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/store"
)

// A integração com o Trend Vision One (docs/visionone.md): só leitura. A página mostra o que
// o antivírus sabe do parque e o patchd não: as máquinas sem a proteção, com o agente
// desconectado ou desatualizado, isoladas, de maior risco, e as CVEs que a Trend vê, as mais
// exploradas primeiro, com as correções (KB e pacote) cruzadas com o que o patchd instala.

// visionOneStore: o que a página lê (store.Postgres).
type visionOneStore interface {
	VisionOneConfig(ctx context.Context) (visionone.Config, error)
	RequestVisionOneSync(ctx context.Context) error
	ClearVisionOneToken(ctx context.Context, by string) error
	VisionOneEndpoints(ctx context.Context) ([]visionone.EndpointRow, error)
	VisionOneEndpointsOf(ctx context.Context, machineID string) ([]visionone.EndpointRow, error)
	VisionOneCVEsOf(ctx context.Context, machineID string, limit int) ([]visionone.CVERow, error)
	VisionOneTopCVEs(ctx context.Context, limit int) ([]store.VisionOneCVESummary, error)
	VisionOneCVETotals(ctx context.Context) (cves, pairs, high int, err error)
	VisionOneRisk(ctx context.Context, limit int) ([]visionone.RiskRow, error)
	VisionOneRiskOf(ctx context.Context, machineID string) (int, bool, error)
}

var _ visionOneStore = (*store.Postgres)(nil)

// WithVisionOne liga a integração (cmd/server: o serviço com a chave mestra das integrações).
func WithVisionOne(s *visionone.Service) Option { return func(a *api) { a.visionOne = s } }

func (a *api) visionOneDB() (visionOneStore, bool) {
	if a.visionOne == nil {
		return nil, false
	}
	s, ok := a.store.(visionOneStore)
	return s, ok
}

// visionOneStale: endpoint sem contato do agente de proteção há mais disso conta como parado.
const visionOneStale = 7 * 24 * time.Hour

type v1Machine struct {
	Name, Href, Detail string
}

type v1CVERow struct {
	CVE, CVSS, Exploit, ExploitClass string
	Attempts, Devices, Matched, Open int
	KBs, Packages                    string
	PatchHint                        string
}

type v1RiskRow struct {
	Name, Href, OS string
	Score          int
}

type v1Section struct {
	Label, State, Detail string
	OK                   bool
}

type visionOneView struct {
	pageBase
	Tab                                  string
	Ready, Enabled, HasToken             bool
	MasterProblem                        string
	Region, Interval, UpdatedBy, Updated string
	LastSync                             string
	Requested                            bool
	SyncError                            string
	Sections                             []v1Section
	Regions                              []visionone.Region
	// Visão geral.
	Endpoints, Matched                   int
	NoProtection, Disconnected, Outdated []v1Machine
	Isolated, NoTrend, EDROff            []v1Machine
	CVEs, CVEPairs, CVEHigh              int
	TopCVEs                              []v1CVERow
	Risk                                 []v1RiskRow
	MoreNoTrend, MoreDisconnected        int
	Lists                                []v1List
}

// v1List: uma lista de máquinas que pedem atenção.
type v1List struct {
	Title, Note string
	Rows        []v1Machine
	More        int
}

// visionOneMaxList: quantos nomes cada lista mostra.
const visionOneMaxList = 50

func trimList(l []v1Machine) ([]v1Machine, int) {
	if len(l) > visionOneMaxList {
		return l[:visionOneMaxList], len(l) - visionOneMaxList
	}
	return l, 0
}

func exploitLabel(l string) (string, string) {
	switch l {
	case "high":
		return "alta", "nivel-critico"
	case "medium":
		return "média", "nivel-atencao"
	case "low":
		return "baixa", ""
	}
	return "—", ""
}

// visionOnePage: GET /painel/visionone (?aba=config: a configuração, só o admin muda).
func (a *api) visionOnePage(w http.ResponseWriter, r *http.Request) {
	v := visionOneView{pageBase: a.base(r, "Trend Vision One", "configuracao"), Regions: visionone.Regions}
	db, ok := a.visionOneDB()
	if !ok {
		v.Error = "A integração com o Trend Vision One precisa do PostgreSQL."
		a.render(w, r, http.StatusOK, "visionone", v)
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	v.Tab = "geral"
	if q.Get("aba") == "config" {
		v.Tab = "config"
	}
	c, err := db.VisionOneConfig(ctx)
	if err != nil {
		a.internalError(w, r, "ler a integração Vision One", err)
		return
	}
	v.Ready, v.Enabled, v.HasToken, v.Region = a.visionOne.Ready(), c.Enabled, c.HasToken, c.Region
	v.MasterProblem = a.visionOne.MasterProblem
	v.Interval, v.UpdatedBy, v.Requested = strconv.Itoa(c.IntervalHours), c.UpdatedBy, c.SyncRequested != nil
	if !c.UpdatedAt.IsZero() && c.UpdatedBy != "" {
		v.Updated = a.stamp(c.UpdatedAt)
	}
	if c.LastSync != nil {
		v.LastSync = a.stamp(*c.LastSync)
		v.SyncError = c.Status.Error
		for _, s := range []struct {
			label string
			sec   visionone.Section
		}{{"Endpoints (proteção e sensor)", c.Status.Endpoints}, {"CVEs dos dispositivos", c.Status.CVEs}, {"Risco dos dispositivos", c.Status.Risk}} {
			x := v1Section{Label: s.label, OK: s.sec.OK}
			switch {
			case s.sec.OK:
				x.State, x.Detail = "ok", fmt.Sprintf("%d registro(s), %d ligado(s) a máquinas do patchd", s.sec.Count, s.sec.Matched)
			case s.sec.Error != "":
				x.State, x.Detail = "falhou", s.sec.Error
			default:
				x.State = "—"
			}
			v.Sections = append(v.Sections, x)
		}
	}
	switch {
	case q.Has("salvo"):
		v.Flash = "Configuração gravada."
	case q.Has("teste"):
		v.Flash = "Conexão com o Vision One conferida: o token foi aceito."
	case q.Has("sincronizar"):
		v.Flash = "Sincronização pedida: começa em até 1 minuto (veja o resultado nesta página)."
	case q.Has("token_apagado"):
		v.Flash = "Token apagado e integração desligada."
	case q.Get("erro") != "":
		v.Error = "Nada foi feito: " + shortError(q.Get("motivo"), 300) + "."
	}
	if v.Tab == "geral" {
		if err := a.visionOneOverview(ctx, db, &v); err != nil {
			a.internalError(w, r, "montar a visão do Vision One", err)
			return
		}
	}
	a.render(w, r, http.StatusOK, "visionone", v)
}

func (a *api) visionOneOverview(ctx context.Context, db visionOneStore, v *visionOneView) error {
	eps, err := db.VisionOneEndpoints(ctx)
	if err != nil {
		return err
	}
	now := a.now()
	names := map[string]string{} // máquina do patchd → nome
	machines, err := a.fleetEquip(ctx)
	if err != nil {
		return err
	}
	for _, m := range machines {
		names[m.ID] = m.Name
	}
	linked := map[string]bool{}
	mk := func(e visionone.EndpointRow, detail string) v1Machine {
		x := v1Machine{Name: e.Name, Detail: detail}
		if e.MachineID != "" {
			x.Href = machinePath(e.MachineID)
		}
		return x
	}
	for _, e := range eps {
		v.Endpoints++
		if e.MachineID != "" {
			v.Matched++
			linked[e.MachineID] = true
		}
		switch {
		case e.EPPStatus == "" && e.EPPVersion == "":
			v.NoProtection = append(v.NoProtection, mk(e, "só o sensor ou sem agente de proteção"))
		case e.EPPStatus == "off" || (e.EPPLastConnected != nil && now.Sub(*e.EPPLastConnected) > visionOneStale):
			d := "agente de proteção desconectado"
			if e.EPPLastConnected != nil {
				d += ", último contato " + a.stamp(*e.EPPLastConnected)
			}
			v.Disconnected = append(v.Disconnected, mk(e, d))
		case e.EPPComponent == "outdatedVersion":
			v.Outdated = append(v.Outdated, mk(e, "padrões e módulos desatualizados"+ifNotEmpty(" · versão ", e.EPPVersion)))
		}
		if e.Isolation == "on" {
			v.Isolated = append(v.Isolated, mk(e, "isolado da rede pelo Vision One"))
		}
		if e.EDRStatus == "disabled" || e.EDRConnectivity == "disconnected" {
			v.EDROff = append(v.EDROff, mk(e, "sensor (detecção e resposta) "+map[bool]string{true: "desligado", false: "desconectado"}[e.EDRStatus == "disabled"]))
		}
	}
	// As máquinas do patchd que o Vision One não conhece: provavelmente sem o antivírus.
	for _, m := range machines {
		if !linked[m.ID] && v.Endpoints > 0 {
			v.NoTrend = append(v.NoTrend, v1Machine{Name: m.Name, Href: machinePath(m.ID), Detail: m.OS})
		}
	}
	v.NoTrend, v.MoreNoTrend = trimList(v.NoTrend)
	v.Disconnected, v.MoreDisconnected = trimList(v.Disconnected)
	v.NoProtection, _ = trimList(v.NoProtection)
	v.Outdated, _ = trimList(v.Outdated)
	v.EDROff, _ = trimList(v.EDROff)
	v.Lists = []v1List{
		{Title: "Máquinas do patchd que o Vision One não conhece", Rows: v.NoTrend, More: v.MoreNoTrend,
			Note: "Nenhum endpoint do Vision One com o mesmo nome ou IP: instale o agente da Trend, ou confira o nome."},
		{Title: "Agente de proteção desconectado", Rows: v.Disconnected, More: v.MoreDisconnected},
		{Title: "Padrões e módulos desatualizados", Rows: v.Outdated},
		{Title: "Sem agente de proteção (só o sensor, ou nada)", Rows: v.NoProtection},
		{Title: "Sensor de detecção e resposta desligado ou desconectado", Rows: v.EDROff},
		{Title: "Isoladas da rede pelo Vision One", Rows: v.Isolated},
	}
	if v.CVEs, v.CVEPairs, v.CVEHigh, err = db.VisionOneCVETotals(ctx); err != nil {
		return err
	}
	top, err := db.VisionOneTopCVEs(ctx, 40)
	if err != nil {
		return err
	}
	for _, t := range top {
		x := v1CVERow{CVE: t.CVE, Attempts: t.ExploitAttempts, Devices: t.Devices, Matched: t.Matched, Open: t.Open,
			KBs: strings.Join(t.KBs, ", "), Packages: strings.Join(t.Packages, ", ")}
		if t.CVSS > 0 {
			x.CVSS = strconv.FormatFloat(t.CVSS, 'f', 1, 64)
		}
		x.Exploit, x.ExploitClass = exploitLabel(t.ExploitActivity)
		switch {
		case len(t.KBs) > 0:
			x.PatchHint = "Windows: aprove e instale o KB em Patch › Sistema"
		case len(t.Packages) > 0:
			x.PatchHint = "Linux: atualize os pacotes (Pendências da máquina ou campanha)"
		default:
			x.PatchHint = "sem correção indicada pela Trend: confira o fabricante do componente"
		}
		v.TopCVEs = append(v.TopCVEs, x)
	}
	risk, err := db.VisionOneRisk(ctx, 20)
	if err != nil {
		return err
	}
	for _, r := range risk {
		x := v1RiskRow{Name: r.DeviceName, OS: r.OS, Score: r.Score}
		if r.MachineID != "" {
			x.Href = machinePath(r.MachineID)
		}
		v.Risk = append(v.Risk, x)
	}
	return nil
}

func ifNotEmpty(prefix, s string) string {
	if s == "" {
		return ""
	}
	return prefix + s
}

func visionOneBack(w http.ResponseWriter, r *http.Request, query string) {
	http.Redirect(w, r, "/painel/visionone?aba=config&"+query, http.StatusSeeOther)
}

func visionOneFail(w http.ResponseWriter, r *http.Request, err error) {
	visionOneBack(w, r, "erro=1&motivo="+url.QueryEscape(err.Error()))
}

// visionOneConfigAction: POST /painel/visionone/config (admin): ligar, região, intervalo e,
// opcional, o token novo (campo de senha: vazio mantém o guardado; nunca volta para a tela).
func (a *api) visionOneConfigAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if _, ok := a.visionOneDB(); !ok {
		http.Redirect(w, r, "/painel/visionone", http.StatusSeeOther)
		return
	}
	interval, err := strconv.Atoi(strings.TrimSpace(r.PostFormValue("intervalo")))
	if err != nil {
		visionOneFail(w, r, errors.New("intervalo em horas, de 1 a 168"))
		return
	}
	enabled, region, token := r.PostFormValue("ligada") == "1", r.PostFormValue("regiao"), r.PostFormValue("token")
	if err := a.visionOne.Save(r.Context(), enabled, region, interval, token, s.Username); err != nil {
		visionOneFail(w, r, err)
		return
	}
	detail := fmt.Sprintf("região %s, a cada %d hora(s), %s", region, interval, map[bool]string{true: "ligada", false: "desligada"}[enabled])
	if strings.TrimSpace(token) != "" {
		detail += ", token trocado"
	}
	a.audit(r, s, "visionone.config", "Trend Vision One", detail)
	visionOneBack(w, r, "salvo=1")
}

// visionOneTokenDeleteAction: POST /painel/visionone/token/apagar (admin).
func (a *api) visionOneTokenDeleteAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	db, ok := a.visionOneDB()
	if !ok {
		http.Redirect(w, r, "/painel/visionone", http.StatusSeeOther)
		return
	}
	if err := db.ClearVisionOneToken(r.Context(), s.Username); err != nil {
		a.internalError(w, r, "apagar o token do Vision One", err)
		return
	}
	a.audit(r, s, "visionone.token_apagado", "Trend Vision One", "token apagado; integração desligada")
	visionOneBack(w, r, "token_apagado=1")
}

// visionOneTestAction: POST /painel/visionone/testar (admin): uma consulta leve com o token guardado.
func (a *api) visionOneTestAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if _, ok := a.visionOneDB(); !ok {
		http.Redirect(w, r, "/painel/visionone", http.StatusSeeOther)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	err := a.visionOne.Test(ctx)
	a.audit(r, s, "visionone.testar", "Trend Vision One", map[bool]string{true: "token aceito", false: "falhou"}[err == nil])
	if err != nil {
		visionOneFail(w, r, err)
		return
	}
	visionOneBack(w, r, "teste=1")
}

// visionOneSyncAction: POST /painel/visionone/sincronizar (admin): pede a sincronização.
func (a *api) visionOneSyncAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	db, ok := a.visionOneDB()
	if !ok {
		http.Redirect(w, r, "/painel/visionone", http.StatusSeeOther)
		return
	}
	if err := db.RequestVisionOneSync(r.Context()); err != nil {
		visionOneFail(w, r, err)
		return
	}
	a.audit(r, s, "visionone.sincronizar", "Trend Vision One", "sincronização pedida")
	http.Redirect(w, r, "/painel/visionone?sincronizar=1", http.StatusSeeOther)
}

// machineVisionOne é o cartão da página da máquina.
type machineVisionOne struct {
	Endpoints []visionone.EndpointRow
	Risk      int
	HasRisk   bool
	CVEs      []v1CVERow
	MoreCVEs  bool
}

// visionOneMachineCVEs: quantas CVEs o cartão mostra.
const visionOneMachineCVEs = 25

// visionOneOf: o que o Vision One sabe da máquina (nil: nada, ou sem a integração).
func (a *api) visionOneOf(ctx context.Context, id string) *machineVisionOne {
	db, ok := a.visionOneDB()
	if !ok {
		return nil
	}
	eps, err := db.VisionOneEndpointsOf(ctx, id)
	if err != nil {
		return nil
	}
	cves, err := db.VisionOneCVEsOf(ctx, id, visionOneMachineCVEs+1)
	if err != nil {
		return nil
	}
	score, has, err := db.VisionOneRiskOf(ctx, id)
	if err != nil || (len(eps) == 0 && len(cves) == 0 && !has) {
		return nil
	}
	m := &machineVisionOne{Endpoints: eps, Risk: score, HasRisk: has}
	if len(cves) > visionOneMachineCVEs {
		cves, m.MoreCVEs = cves[:visionOneMachineCVEs], true
	}
	for _, c := range cves {
		x := v1CVERow{CVE: c.CVE, Attempts: c.ExploitAttempts, KBs: strings.Join(c.KBs, ", ")}
		if c.CVSS > 0 {
			x.CVSS = strconv.FormatFloat(c.CVSS, 'f', 1, 64)
		}
		x.Exploit, x.ExploitClass = exploitLabel(c.ExploitActivity)
		var pk []string
		for _, l := range c.Linux {
			if l.Package != "" {
				pk = append(pk, l.Package+ifNotEmpty(" ≥ ", l.MinVersion))
			}
		}
		x.Packages = strings.Join(pk, ", ")
		x.PatchHint = c.Status
		m.CVEs = append(m.CVEs, x)
	}
	return m
}

// FleetMachines: as máquinas do parque com o nome e os IPs, para o vínculo com o Vision One
// (cmd/server).
func FleetMachines(ctx context.Context, st Store) ([]visionone.Machine, error) {
	a := &api{store: st, now: func() time.Time { return time.Now().UTC() }}
	list, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]visionone.Machine, 0, len(list))
	for _, e := range list {
		m := visionone.Machine{ID: e.ID, Hostname: e.Name}
		for _, ip := range e.ips {
			m.IPs = append(m.IPs, ip.String())
		}
		if e.IP != "" {
			m.IPs = append(m.IPs, e.IP)
		}
		out = append(out, m)
	}
	return out, nil
}
