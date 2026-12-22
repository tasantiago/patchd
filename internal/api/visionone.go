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
	VisionOneDeviceFindings(ctx context.Context) ([]store.VisionOneDeviceFindings, error)
	ShieldPolicy(ctx context.Context) (store.ShieldPolicyRow, bool, error)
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

// visionOneStale marks old Trend communication, not a stopped local service.
const visionOneStale = 7 * 24 * time.Hour

type v1CVERow struct {
	CVE, CVSS, Exploit, ExploitClass string
	Attempts, Devices, Matched, Open int
	KBs, Packages                    string
	PatchHint                        string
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
	CVEs, CVEPairs, CVEHigh              int
	TopCVEs                              []v1CVERow
	Devices                              v1DevicesView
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
	v := visionOneView{pageBase: a.base(r, "Antivírus e risco · Trend Vision One", "visionone"), Regions: visionone.Regions}
	db, ok := a.visionOneDB()
	if !ok {
		v.Error = "A integração com o Trend Vision One precisa do PostgreSQL."
		a.render(w, r, http.StatusOK, "visionone", v)
		return
	}
	ctx := r.Context()
	q := r.URL.Query()
	v.Tab = "geral"
	if v1OneOf(q.Get("aba"), "config", "vulnerabilidades", "sincronizacao") {
		v.Tab = q.Get("aba")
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
		v.Devices, err = a.visionOneDeviceView(ctx, db, c, parseV1DeviceQuery(q))
		if err != nil {
			a.internalError(w, r, "montar a visão operacional da Trend", err)
			return
		}
	}
	if v.Tab == "vulnerabilidades" {
		if err := a.visionOneOverview(ctx, db, &v); err != nil {
			a.internalError(w, r, "montar a visão do Vision One", err)
			return
		}
	}
	a.render(w, r, http.StatusOK, "visionone", v)
}

func (a *api) visionOneOverview(ctx context.Context, db visionOneStore, v *visionOneView) error {
	var err error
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

// visionOneRefuse: a recusa volta para a tela com o motivo; a falha do banco vai para o log.
func (a *api) visionOneRefuse(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, visionone.ErrStorage) {
		a.internalError(w, r, what, err)
		return
	}
	visionOneFail(w, r, err)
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
		a.visionOneRefuse(w, r, "gravar a integração do Vision One", err)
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
		a.visionOneRefuse(w, r, "testar o Vision One", err)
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
		if !errors.Is(err, visionone.ErrNotConfigured) {
			a.internalError(w, r, "pedir a sincronização do Vision One", err)
			return
		}
		visionOneFail(w, r, err)
		return
	}
	a.audit(r, s, "visionone.sincronizar", "Trend Vision One", "sincronização pedida")
	http.Redirect(w, r, "/painel/visionone?sincronizar=1", http.StatusSeeOther)
}

// machineVisionOne é o cartão da página da máquina.
type machineVisionOne struct {
	PanelHref            string
	SourceState, Updated string
	Endpoints            []visionone.EndpointRow
	Risk                 int
	HasRisk              bool
	CVEs                 []v1CVERow
	MoreCVEs             bool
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
	m := &machineVisionOne{Endpoints: eps, Risk: score, HasRisk: has, PanelHref: "/painel/visionone?" + url.Values{"maquina": {id}}.Encode() + "#v1-computadores"}
	if c, e := db.VisionOneConfig(ctx); e == nil {
		m.SourceState = v1SectionState(c, c.Status.Endpoints, a.now())
		if c.LastSync != nil {
			m.Updated = a.stamp(*c.LastSync)
		}
	}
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
