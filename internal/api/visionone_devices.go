package api

import (
	"context"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/shield"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

const visionOnePageSize = 50

func v1OneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}

type v1Device struct {
	Key, MachineID, Name, IP, OS, Place, User                                     string
	InPatchD                                                                      bool
	Ring                                                                          int
	Endpoints                                                                     []visionone.EndpointRow
	GUIDs, Versions, Products, RawStatus                                          []string
	LastConnected, LastSeen, ServicesAt                                           *time.Time
	Services                                                                      *protocol.RunningServices
	ServicesKnown, ServicesRunning                                                bool
	ServicesDetail                                                                string
	Risk                                                                          int
	HasRisk                                                                       bool
	CVEs, Open, High, Unknown                                                     int
	FindingsKnown                                                                 bool
	Attempts                                                                      int64
	Status, Label, Level, Reason, Action                                          string
	NoProtection, Stopped, Disconnected, Unmatched, Outdated, SensorOff, Isolated bool
	Href, Contact, ServiceTime                                                    string
}

type v1DeviceQuery struct {
	Q, State, Order, Scope, Group, Machine string
	Page                                   int
}

func parseV1DeviceQuery(u url.Values) v1DeviceQuery {
	q := v1DeviceQuery{Q: texto.Clip(strings.TrimSpace(u.Get("q")), 100), State: u.Get("situacao"), Order: u.Get("ordem"), Scope: u.Get("origem"), Group: u.Get("grupo"), Machine: texto.Clip(u.Get("maquina"), 128), Page: 1}
	if !v1OneOf(q.State, "sem_protecao", "parado", "desconectado", "sem_vinculo", "desatualizado", "sensor", "isolado", "afetadas", "ativo", "desconhecido") {
		q.State = ""
	}
	if !v1OneOf(q.Order, "nome", "pendencias", "contato") {
		q.Order = "risco"
	}
	if !v1OneOf(q.Scope, "todas", "trend") {
		q.Scope = "patchd"
	}
	if n, e := strconv.Atoi(q.Group); e != nil || n < 0 || n > 9 {
		q.Group = ""
	}
	if n, e := strconv.Atoi(u.Get("pagina")); e == nil && n > 0 {
		q.Page = n
	}
	return q
}

func (q v1DeviceQuery) href(path string, page int) string {
	u := url.Values{}
	for k, v := range map[string]string{"q": q.Q, "situacao": q.State, "ordem": q.Order, "origem": q.Scope, "grupo": q.Group, "maquina": q.Machine} {
		if v != "" {
			u.Set(k, v)
		}
	}
	if page > 1 {
		u.Set("pagina", strconv.Itoa(page))
	}
	return path + "?" + u.Encode()
}

type v1DeviceCard struct {
	Label, Note, Href, CSV, Level string
	Count                         int
	Active                        bool
}
type v1DevicesView struct {
	Query                                     v1DeviceQuery
	Rows                                      []v1Device
	Cards                                     []v1DeviceCard
	Total, Filtered, First, Last, Page, Pages int
	CSV, Previous, Next                       string
	EndpointState, RiskState, CVEState        string
}

func v1SectionCurrent(c visionone.Config, section visionone.Section, now time.Time) bool {
	return c.Enabled && c.LastSync != nil && !c.LastSync.IsZero() && !c.LastSync.After(now.Add(time.Minute)) &&
		now.Sub(*c.LastSync) <= max(24*time.Hour, time.Duration(c.IntervalHours)*2*time.Hour) && c.Status.Error == "" && section.OK
}

func v1SectionState(c visionone.Config, section visionone.Section, now time.Time) string {
	if v1SectionCurrent(c, section, now) {
		return "Atualizado"
	}
	if c.LastSync == nil {
		return "Ainda não sincronizado"
	}
	if !c.Enabled {
		return "Integração desligada; dados anteriores"
	}
	if !section.OK || c.Status.Error != "" {
		return "Última consulta falhou; dados anteriores"
	}
	return "Dados antigos; sincronize novamente"
}

// One row per active PatchD machine. Unmatched Trend identities are kept as
// separate rows, without merging devices on a hostname guess.
func buildV1Devices(machines []equip, eps []visionone.EndpointRow, risks []visionone.RiskRow, findings []store.VisionOneDeviceFindings) []v1Device {
	rows := map[string]*v1Device{}
	for _, m := range machines {
		seen := m.LastSeen
		rows["machine:"+m.ID] = &v1Device{Key: "machine:" + m.ID, MachineID: m.ID, InPatchD: true, Name: m.Name, IP: m.IP, OS: m.OS, Place: m.localText(), User: usersSummary(m.Users), Ring: m.Ring, LastSeen: &seen, Href: machinePath(m.ID)}
	}
	get := func(mid, key, name, os string) *v1Device {
		if r := rows["machine:"+mid]; mid != "" && r != nil {
			return r
		}
		if r := rows[key]; r != nil {
			return r
		}
		r := &v1Device{Key: key, Name: name, OS: os, Ring: -1}
		rows[key] = r
		return r
	}
	for _, e := range eps {
		r := get(e.MachineID, "endpoint:"+e.AgentGUID, e.Name, e.OSName)
		r.Endpoints = append(r.Endpoints, e)
		if r.IP == "" {
			r.IP = strings.Join(e.IPs, ", ")
		}
		r.GUIDs = append(r.GUIDs, e.AgentGUID)
		if e.EPPVersion != "" {
			r.Versions = append(r.Versions, e.EPPVersion)
		}
		if e.EPPProducts != "" {
			r.Products = append(r.Products, e.EPPProducts)
		}
		if e.EPPStatus != "" {
			r.RawStatus = append(r.RawStatus, e.EPPStatus)
		}
		if e.EPPLastConnected != nil && (r.LastConnected == nil || e.EPPLastConnected.After(*r.LastConnected)) {
			at := *e.EPPLastConnected
			r.LastConnected = &at
		}
	}
	for _, f := range findings {
		r := get(f.MachineID, "asrm:"+f.DeviceID, f.Name, "")
		r.CVEs, r.Open, r.High, r.Unknown, r.Attempts = f.CVEs, f.Open, f.High, f.Unknown, f.Attempts
	}
	for _, risk := range risks {
		r := get(risk.MachineID, "asrm:"+risk.DeviceID, risk.DeviceName, risk.OS)
		if !r.HasRisk || risk.Score > r.Risk {
			r.Risk = risk.Score
			r.HasRisk = true
		}
	}
	out := make([]v1Device, 0, len(rows))
	for _, r := range rows {
		out = append(out, *r)
	}
	return out
}

func classifyV1Device(r *v1Device, policy shield.AntivirusServices, c visionone.Config, now time.Time) {
	if ok, detail := policy.Evaluate(r.Services, r.ServicesAt, now); ok != nil {
		r.ServicesKnown, r.ServicesRunning, r.ServicesDetail = true, *ok, detail
	}
	present, active, off, noAgent := false, false, false, len(r.Endpoints) > 0
	for _, e := range r.Endpoints {
		reported := e.EPPStatus != "" || e.EPPVersion != "" || e.EPPProducts != "" || e.EPPLastConnected != nil || e.EPPComponent != "" || e.EPPPolicy != ""
		present = present || v1OneOf(e.EPPStatus, "on", "off") || e.EPPVersion != "" || e.EPPProducts != "" || e.EPPLastConnected != nil || v1OneOf(e.EPPComponent, "latestVersion", "outdatedVersion")
		noAgent = noAgent && !reported
		active = active || e.EPPStatus == "on"
		off = off || e.EPPStatus == "off"
		r.Outdated = r.Outdated || e.EPPComponent == "outdatedVersion"
		r.SensorOff = r.SensorOff || e.EDRStatus == "disabled" || e.EDRConnectivity == "disconnected"
		r.Isolated = r.Isolated || e.Isolation == "on"
	}
	current := v1SectionCurrent(c, c.Status.Endpoints, now)
	r.Disconnected = off || r.LastConnected != nil && now.Sub(*r.LastConnected) > visionOneStale
	r.Unmatched = r.InPatchD && len(r.Endpoints) == 0 && current
	// An offline EPP connection is not evidence that its Windows service stopped.
	r.Stopped = present && r.ServicesKnown && !r.ServicesRunning
	r.NoProtection = noAgent && current && !(r.ServicesKnown && r.ServicesRunning)
	r.Status, r.Label, r.Level = "desconhecido", "Sem evidência suficiente", "neutro"
	r.Reason, r.Action = "A fonte não confirma o estado da proteção.", "Conferir coleta, vínculo e comunicação."
	switch {
	case r.Stopped:
		r.Status, r.Label, r.Level = "parado", "Instalado, serviço não ativo", "critico"
		r.Reason, r.Action = r.ServicesDetail, "Verificar os serviços e a autoproteção do antivírus."
	case r.ServicesKnown && r.ServicesRunning:
		r.Status, r.Label, r.Level = "ativo", "Serviços ativos", "ok"
		r.Reason, r.Action = r.ServicesDetail, "Acompanhar proteção e comunicação na Trend."
	case r.Disconnected:
		r.Status, r.Label, r.Level = "desconectado", "Desconectado na Trend", "atencao"
		r.Reason, r.Action = "O agente de proteção está off ou sem contato há mais de 7 dias. Isso não comprova serviço parado.", "Conferir rede, contato com a Trend e serviços locais."
	case r.NoProtection:
		r.Status, r.Label, r.Level = "sem_protecao", "Sem antivírus identificado", "critico"
		r.Reason, r.Action = "O endpoint não informa agente de proteção (EPP) na Trend.", "Confirmar a instalação do antivírus no equipamento."
	case r.Unmatched:
		r.Status, r.Label, r.Level = "sem_vinculo", "Sem vínculo com a Trend", "atencao"
		r.Reason, r.Action = "Nenhum endpoint foi associado a esta máquina; não comprova ausência do antivírus.", "Conferir cadastro, nome/IP e instalação."
	case active && current:
		r.Status, r.Label, r.Level = "ativo", "Conectado na Trend", "ok"
		r.Reason, r.Action = "A Trend informa conexão ativa do agente de proteção.", "Acompanhar versões e vulnerabilidades."
	}
	if !current && len(r.Endpoints) > 0 && !(r.ServicesKnown && r.ServicesRunning) && !r.Stopped {
		r.Status, r.Label, r.Level = "desconhecido", "Dados anteriores da Trend", "neutro"
		r.Reason = "A última situação conhecida não confirma o estado atual. " + r.Reason
	}
	if len(r.Endpoints) > 1 && !r.ServicesKnown {
		r.Status, r.Label, r.Level = "desconhecido", "Múltiplos endpoints; conferir", "neutro"
		r.Reason = "Há mais de um endpoint Trend ligado a este computador. Confira os vínculos antes de concluir o estado da proteção."
		r.NoProtection = false
	}
}

func v1DeviceMatches(r v1Device, state string) bool {
	switch state {
	case "":
		return true
	case "sem_protecao":
		return r.NoProtection
	case "parado":
		return r.Stopped
	case "desconectado":
		return r.Disconnected
	case "sem_vinculo":
		return r.Unmatched
	case "desatualizado":
		return r.Outdated
	case "sensor":
		return r.SensorOff
	case "isolado":
		return r.Isolated
	case "afetadas":
		return r.HasRisk && r.Risk > 0 || r.Open > 0
	default:
		return r.Status == state
	}
}

func selectV1Devices(rows []v1Device, q v1DeviceQuery) []v1Device {
	out := []v1Device{}
	for _, r := range rows {
		if q.Scope == "patchd" && !r.InPatchD || q.Scope == "trend" && r.InPatchD || q.Group != "" && (!r.InPatchD || strconv.Itoa(r.Ring) != q.Group) || q.Machine != "" && r.MachineID != q.Machine {
			continue
		}
		if q.Q != "" && !strings.Contains(strings.ToLower(strings.Join([]string{r.Name, r.IP, r.OS, r.Place, r.User, r.MachineID, strings.Join(r.GUIDs, " "), strings.Join(r.Products, " ")}, " ")), strings.ToLower(q.Q)) {
			continue
		}
		if !v1DeviceMatches(r, q.State) {
			continue
		}
		out = append(out, r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch q.Order {
		case "risco":
			if a.HasRisk != b.HasRisk {
				return a.HasRisk
			}
			if a.Risk != b.Risk {
				return a.Risk > b.Risk
			}
			if a.High != b.High {
				return a.High > b.High
			}
			if a.Open != b.Open {
				return a.Open > b.Open
			}
		case "pendencias":
			if a.Open != b.Open {
				return a.Open > b.Open
			}
			if a.High != b.High {
				return a.High > b.High
			}
		case "contato":
			if (a.LastConnected == nil) != (b.LastConnected == nil) {
				return a.LastConnected == nil
			}
			if a.LastConnected != nil && !a.LastConnected.Equal(*b.LastConnected) {
				return a.LastConnected.Before(*b.LastConnected)
			}
		}
		if !strings.EqualFold(a.Name, b.Name) {
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		}
		return a.Key < b.Key
	})
	return out
}

func (a *api) loadV1Devices(ctx context.Context, db visionOneStore, c visionone.Config) ([]v1Device, error) {
	inv, err := a.store.InventoryList(ctx)
	if err != nil {
		return nil, err
	}
	machines := buildEquip(inv, a.now())
	assets, err := a.assetMap(ctx)
	if err != nil {
		return nil, err
	}
	withAssets(machines, assets)
	eps, err := db.VisionOneEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	risks, err := db.VisionOneRisk(ctx, 0)
	if err != nil {
		return nil, err
	}
	findings, err := db.VisionOneDeviceFindings(ctx)
	if err != nil {
		return nil, err
	}
	policy := shield.Default().AntivirusServices
	p, found, err := db.ShieldPolicy(ctx)
	if err != nil {
		return nil, err
	}
	if found {
		parsed, e := shield.Parse(p.Body)
		if e != nil {
			return nil, e
		}
		policy = parsed.AntivirusServices
	}
	states := map[string]*protocol.MachineState{}
	for _, m := range inv {
		states[m.ID] = m.State
	}
	rows := buildV1Devices(machines, eps, risks, findings)
	for i := range rows {
		r := &rows[i]
		if state := states[r.MachineID]; state != nil {
			r.Services = state.Services
			r.ServicesAt = &state.CollectedAt
		}
		classifyV1Device(r, policy, c, a.now())
		r.FindingsKnown = r.CVEs > 0 || v1SectionCurrent(c, c.Status.CVEs, a.now())
		if r.LastConnected != nil {
			r.Contact = a.stamp(*r.LastConnected)
		}
		if r.ServicesAt != nil {
			r.ServiceTime = a.stamp(*r.ServicesAt)
		}
	}
	return rows, nil
}

func (a *api) visionOneDeviceView(ctx context.Context, db visionOneStore, c visionone.Config, q v1DeviceQuery) (v1DevicesView, error) {
	v := v1DevicesView{Query: q, EndpointState: v1SectionState(c, c.Status.Endpoints, a.now()), RiskState: v1SectionState(c, c.Status.Risk, a.now()), CVEState: v1SectionState(c, c.Status.CVEs, a.now())}
	rows, err := a.loadV1Devices(ctx, db, c)
	if err != nil {
		return v, err
	}
	cohortQuery := q
	cohortQuery.State = ""
	cohort := selectV1Devices(rows, cohortQuery)
	v.Total = len(cohort)
	for _, card := range []struct{ state, label, note, level string }{
		{"sem_protecao", "Sem antivírus identificado", "Sem EPP informado; confirme a instalação.", "critico"},
		{"parado", "Instalado e inativo", "Serviço obrigatório fora de execução, segundo o agente.", "critico"},
		{"afetadas", "Mais afetadas", "Índice de risco ou vulnerabilidades abertas.", "atencao"},
		{"desconectado", "Desconectados da Trend", "Conexão off ou sem contato há mais de 7 dias.", "atencao"},
		{"sem_vinculo", "Sem vínculo com a Trend", "Conferir o cadastro; não comprova ausência de antivírus.", "neutro"},
		{"desatualizado", "Proteção desatualizada", "Padrões ou módulos desatualizados na Trend.", "atencao"},
	} {
		cq := cohortQuery
		cq.State = card.state
		count := 0
		for _, r := range cohort {
			if v1DeviceMatches(r, card.state) {
				count++
			}
		}
		v.Cards = append(v.Cards, v1DeviceCard{Label: card.label, Note: card.note, Level: card.level, Count: count, Active: q.State == card.state, Href: cq.href("/painel/visionone", 1) + "#v1-computadores", CSV: cq.href("/painel/visionone/equipamentos.csv", 1)})
	}
	filtered := selectV1Devices(cohort, q)
	v.Filtered = len(filtered)
	v.Pages = max(1, (v.Filtered+visionOnePageSize-1)/visionOnePageSize)
	v.Page = min(q.Page, v.Pages)
	start := (v.Page - 1) * visionOnePageSize
	end := min(start+visionOnePageSize, v.Filtered)
	v.Rows = filtered[start:end]
	v.Last = end
	if v.Filtered > 0 {
		v.First = start + 1
	}
	v.CSV = q.href("/painel/visionone/equipamentos.csv", 1)
	if v.Page > 1 {
		v.Previous = q.href("/painel/visionone", v.Page-1) + "#v1-computadores"
	}
	if v.Page < v.Pages {
		v.Next = q.href("/painel/visionone", v.Page+1) + "#v1-computadores"
	}
	return v, nil
}
