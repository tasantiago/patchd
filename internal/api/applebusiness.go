package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/export"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/version"
)

func WithAppleBusiness(service *ab.Service) Option { return func(a *api) { a.apple = service } }

var appleOperationPermissions = map[string]string{
	"save": ab.PermissionConfigure, "disable": ab.PermissionConfigure, "test": ab.PermissionConfigure, "sync": ab.PermissionSync,
	"authorize": ab.PermissionBlueprintManage, "blueprint_create": ab.PermissionBlueprintManage, "blueprint_edit": ab.PermissionBlueprintManage,
	"campaign_preview": ab.PermissionCampaignCreate, "campaign_create": ab.PermissionCampaignRun, "campaign_change": ab.PermissionCampaignRun,
	"link": ab.PermissionAssociate, "permissions": ab.PermissionConfigure, "exception": ab.PermissionConfigure,
	"association_preview": ab.PermissionAssociate, "association_execute": ab.PermissionAssociate,
}

func appleOperationTab(op string) string {
	switch op {
	case "save", "disable", "test", "permissions":
		return "settings"
	case "sync":
		return "sync"
	case "authorize", "blueprint_create", "blueprint_edit", "association_preview", "association_execute":
		return "blueprints"
	case "campaign_preview", "campaign_create", "campaign_change":
		return "campaigns"
	case "link", "exception":
		return "devices"
	}
	return "overview"
}

func (a *api) appleAllowed(ctx context.Context, s panel.Session, permission string) bool {
	if s.Role == panel.RoleAdmin {
		return true
	}
	if permission == ab.PermissionView {
		return true
	}
	if a.apple == nil {
		return false
	}
	ok, err := a.apple.Repo.HasPermission(ctx, s.Username, permission)
	return err == nil && ok
}

func (a *api) appleAction(next func(http.ResponseWriter, *http.Request, panel.Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		s, _, ok, err := a.currentSession(r)
		if err != nil {
			a.internalError(w, r, "conferir sessão", err)
			return
		}
		if !ok {
			a.toLogin(w, r)
			return
		}
		permission := appleOperationPermissions[r.PathValue("op")]
		if permission == "" {
			permission = ab.PermissionConfigure
		}
		if !a.appleAllowed(r.Context(), s, permission) {
			a.audit(r, s, "acesso.negado", "Apple Business", permission)
			http.Error(w, "Sem permissão para esta operação.", http.StatusForbidden)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		next(w, r.WithContext(context.WithValue(r.Context(), sessionKey{}, s)), s)
	}
}

type appleWarrantyRow struct{ Name, Status, Start, End string }

type appleChart struct {
	Label          string
	Count, Percent int
}
type appleDeviceRow struct {
	D                                     ab.Device
	Status, Managed, Version, Build, Seen string
}
type applePageView struct {
	stamp    func(time.Time) string
	Warranty []appleWarrantyRow

	ActiveBlueprints int

	LatestGlobal, LatestCompatible string

	LastSyncLabel, NextSyncLabel, LastAuthLabel string
	Imported                                    int

	DeviceHistory []ab.Device
	CanCancel     bool

	pageBase
	Tab                                                                                                                  string
	C                                                                                                                    ab.Integration
	KeyReady                                                                                                             bool
	CanConfigure, CanSync, CanBlueprints, CanCampaigns, CanExecute, CanAssociate, CanExport                              bool
	Devices                                                                                                              []appleDeviceRow
	Blueprints                                                                                                           []ab.Blueprint
	Configurations                                                                                                       []ab.Resource
	Runs                                                                                                                 []ab.SyncRun
	Audits                                                                                                               []ab.Audit
	Campaigns                                                                                                            []campaign.Campaign
	CampaignDevices                                                                                                      []ab.CampaignDevice
	Campaign                                                                                                             *campaign.Campaign
	CampaignSpec                                                                                                         *ab.CampaignSpec
	Preview                                                                                                              *ab.Preview
	Association                                                                                                          *ab.AssociationPreview
	SpecJSON                                                                                                             string
	Result                                                                                                               map[string]string
	Q, State, Sort                                                                                                       string
	Prev, Next                                                                                                           string
	Total, Macs, Org, MDM, Agent, Hybrid, Compliant, Denominator, Unknown, Pending, FileVault, Firewall, ActiveCampaigns int
	Percent                                                                                                              int
	Versions, Models, Platforms, BlueprintCounts                                                                         []appleChart
	Permissions                                                                                                          []string
	Scope                                                                                                                scopeForm
	Selected                                                                                                             *appleDeviceRow
	Catalog                                                                                                              []ab.CatalogVersion
	CatalogAt                                                                                                            string
	Now, Deadline                                                                                                        string
}

var appleTabs = [][2]string{{"overview", "Visão geral"}, {"devices", "Dispositivos"}, {"blueprints", "Blueprints"}, {"configurations", "Configurações"}, {"updates", "Atualizações"}, {"campaigns", "Campanhas"}, {"compliance", "Compliance"}, {"sync", "Sincronizações"}, {"audit", "Auditoria"}, {"settings", "Conexão"}}

func appleTabPermission(tab string) string {
	switch tab {
	case "devices":
		return ab.PermissionInventory
	case "blueprints", "configurations":
		return ab.PermissionBlueprintView
	case "updates", "compliance":
		return ab.PermissionCompliance
	case "campaigns":
		return ab.PermissionCampaignCreate
	case "audit", "sync":
		return ab.PermissionAudit
	case "settings":
		return ab.PermissionConfigure
	}
	return ab.PermissionView
}

func (v applePageView) Tabs() []settingsNavItem {
	var out []settingsNavItem
	for _, t := range appleTabs {
		if slices.Contains(v.Permissions, appleTabPermission(t[0])) || t[0] == "sync" && slices.Contains(v.Permissions, ab.PermissionSync) {
			out = append(out, settingsNavItem{Label: t[1], Href: "/painel/apple?tab=" + t[0], Active: v.Tab == t[0]})
		}
	}
	return out
}

func appleStateLabel(status string) string {
	labels := map[string]string{ab.StatusOutOfScope: "Fora do parque ativo",
		ab.StatusWaiting: "Aguardando início", ab.StatusValidation: "Aguardando validação", ab.StatusAssociation: "Elegível para associação", ab.StatusAssociating: "Associação em andamento", ab.StatusAssociated: "Blueprint associado", ab.StatusPending: "Atualização pendente", ab.StatusUpdated: "Atualizado", ab.StatusIncompatible: "Incompatível", ab.StatusNoMDM: "Sem gerenciamento MDM", ab.StatusStale: "Inventário desatualizado", ab.StatusPolicyConflict: "Conflito de políticas", ab.StatusCommunication: "Falha de comunicação", ab.StatusAssociationFailed: "Falha de associação", ab.StatusOverdue: "Fora do prazo", ab.StatusCancelled: "Cancelado", ab.StatusException: "Exceção autorizada", ab.StatusUnknown: "Estado desconhecido"}
	if s := labels[status]; s != "" {
		return s
	}
	return status
}

// appleWord: o que o banco guarda da sincronização, da campanha e da auditoria, como a pessoa lê. O que não está aqui sai como veio (o erro da Apple, por exemplo).
func appleWord(s string) string {
	words := map[string]string{
		"queued": "na fila", "running": "em andamento", "complete": "completa", "partial": "parcial", "failed": "falhou", "interrupted": "interrompida",
		campaign.StateDone: "concluída", campaign.StateRunning: "em andamento",
		"configure": "configurar a integração", "request_sync": "pedir a sincronização", "sync": "sincronizar", "validate_permissions": "testar as permissões",
		"authorize_blueprint": "autorizar o Blueprint", "permissions": "permissões da pessoa", "create_campaign": "criar a campanha", "campaign_state": "estado da campanha",
		"associate_blueprint": "associar o Blueprint", "create_blueprint_requested": "pedir um Blueprint novo", "compliance_exception": "exceção de conformidade",
		"blueprint_devices_add": "associar equipamentos ao Blueprint", "blueprint_devices_remove": "tirar equipamentos do Blueprint",
		"merge_agent_projection": "juntar o registro do agente", "merge_inventory_identity": "juntar o registro da Apple", "manual_link": "vincular à mão", "webhook_received": "aviso da Apple recebido",
		"export_inventory": "exportar o inventário", "export_campaign": "exportar a campanha",
		"saved": "salvo", "authorized": "autorizado", "read_only": "só leitura", "read_probes_only": "só consultas de leitura", "created": "criada", "requested": "pedido", "confirmed": "confirmado",
		"exported": "exportado", "linked": "vinculado", "history_preserved": "histórico preservado", "sync_queued": "sincronização na fila",
	}
	if w := words[s]; w != "" {
		return w
	}
	return appleStateLabel(s)
}

// When: a data no fuso do painel.
func (v applePageView) When(at any) string {
	t, ok := at.(time.Time)
	if p, isPtr := at.(*time.Time); isPtr && p != nil {
		t, ok = *p, true
	}
	if !ok || t.IsZero() || v.stamp == nil {
		return "—"
	}
	return v.stamp(t)
}

func appleBool(b *bool) string {
	if b == nil {
		return "Desconhecido"
	}
	if *b {
		return "Sim"
	}
	return "Não"
}

func chartRows(counts map[string]int, total int) []appleChart {
	var out []appleChart
	for label, count := range counts {
		if label == "" {
			label = "Desconhecido"
		}
		pct := 0
		if total > 0 {
			pct = count * 100 / total
		}
		out = append(out, appleChart{label, count, pct})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func (a *api) appleView(r *http.Request, s panel.Session) (applePageView, error) {
	v := applePageView{stamp: a.stamp, pageBase: a.baseFor(r.Context(), s, "Apple Business", "apple"), Tab: r.URL.Query().Get("tab"), Permissions: []string{}, Now: a.now().In(a.panelLocation()).Format("2006-01-02T15:04"), Deadline: a.now().Add(7 * 24 * time.Hour).In(a.panelLocation()).Format("2006-01-02T15:04")}
	known := false
	for _, t := range appleTabs {
		known = known || t[0] == v.Tab
	}
	if !known {
		v.Tab = "overview"
	}
	if a.apple == nil {
		return v, errors.New("a integração Apple Business exige PostgreSQL; configure o banco e reinicie o servidor")
	}
	for _, p := range ab.Permissions {
		if a.appleAllowed(r.Context(), s, p) {
			v.Permissions = append(v.Permissions, p)
		}
	}
	if !slices.Contains(v.Permissions, appleTabPermission(v.Tab)) && !(v.Tab == "sync" && slices.Contains(v.Permissions, ab.PermissionSync)) {
		return v, ab.ErrForbidden
	}
	v.KeyReady = a.apple.Ready()
	var err error
	if v.C, err = a.apple.Repo.Integration(r.Context()); err != nil {
		return v, err
	}
	formatTime := func(at *time.Time) string {
		if at == nil {
			return "Ainda não confirmada"
		}
		return a.stamp(*at)
	}
	v.LastSyncLabel, v.NextSyncLabel, v.LastAuthLabel = formatTime(v.C.LastSync), formatTime(v.C.NextSync), formatTime(v.C.AuthenticatedAt)
	v.CanConfigure = slices.Contains(v.Permissions, ab.PermissionConfigure)
	v.CanSync = slices.Contains(v.Permissions, ab.PermissionSync)
	v.CanBlueprints = slices.Contains(v.Permissions, ab.PermissionBlueprintManage)
	v.CanCampaigns = slices.Contains(v.Permissions, ab.PermissionCampaignCreate)
	v.CanExecute = slices.Contains(v.Permissions, ab.PermissionCampaignRun)
	v.CanAssociate = slices.Contains(v.Permissions, ab.PermissionAssociate)
	v.CanExport = slices.Contains(v.Permissions, ab.PermissionExport)
	snapshot, err := a.apple.Repo.Snapshot(r.Context())
	if err != nil {
		return v, err
	}
	v.Blueprints, v.Configurations = snapshot.Blueprints, snapshot.Configurations
	configurationByID := map[string]ab.Resource{}
	for _, r := range snapshot.Configurations {
		configurationByID[r.ID] = r
	}
	blueprintNames := map[string]string{}
	for i := range v.Blueprints {
		b := &v.Blueprints[i]
		if b.Present {
			v.ActiveBlueprints++
		}
		blueprintNames[b.ID] = b.Attributes.Name
		b.Configurations = slices.Clone(b.Configurations)
		for j, r := range b.Configurations {
			if rich, ok := configurationByID[r.ID]; ok {
				b.Configurations[j] = rich
			}
		}
	}
	versions, models, platforms, bps := map[string]int{}, map[string]int{}, map[string]int{}, map[string]int{}
	for _, d := range snapshot.Devices {
		d.Evaluation = ab.Evaluate(d, v.C.Policy, a.now())
		if d.OrgID != "" || d.MDMID != "" {
			v.Imported++
		}
		v.Total++
		if d.IsMac() {
			v.Macs++
		}
		if d.OrgPresent != nil && *d.OrgPresent {
			v.Org++
		}
		if d.Managed != nil && *d.Managed {
			v.MDM++
		}
		if d.HasAgent {
			v.Agent++
		}
		if d.HasAgent && d.Managed != nil && *d.Managed {
			v.Hybrid++
		}
		if d.Evaluation.Eligible {
			v.Denominator++
		}
		if d.Evaluation.Status == ab.StatusUpdated {
			v.Compliant++
		} else if d.Evaluation.Status == ab.StatusPending {
			v.Pending++
		} else {
			v.Unknown++
		}
		row := appleDeviceRow{D: d, Status: appleStateLabel(d.Evaluation.Status), Managed: appleBool(d.Managed), Version: "Desconhecida", Build: "Desconhecida", Seen: "Desconhecido"}
		if evidence := d.Evidence(a.now(), time.Duration(v.C.Policy.MaxAgeHours)*time.Hour); evidence != nil {
			row.Version = evidence.Version
			row.Build = dash(evidence.Build)
			row.Seen = a.stamp(evidence.ObservedAt)
			if evidence.FileVault != nil && *evidence.FileVault {
				v.FileVault++
			}
			if evidence.Firewall != nil && *evidence.Firewall {
				v.Firewall++
			}
		}
		if d.IsMac() {
			versions[row.Version]++
		}
		models[d.Model]++
		platforms[d.Platform]++
		for _, id := range d.BlueprintIDs {
			label := blueprintNames[id]
			if label == "" {
				label = id
			}
			bps[label]++
		}
		v.Devices = append(v.Devices, row)
		if r.URL.Query().Get("device") == d.ID {
			cp := row
			v.Selected = &cp
		}
	}
	if v.Selected != nil {
		for _, resource := range v.Selected.D.Warranty {
			var coverage struct {
				Description string     `json:"description"`
				Status      string     `json:"status"`
				Start       *time.Time `json:"startDateTime"`
				End         *time.Time `json:"endDateTime"`
			}
			if json.Unmarshal(resource.Attributes, &coverage) != nil {
				continue
			}
			row := appleWarrantyRow{Name: coverage.Description, Status: "Não informado", Start: "Não informado", End: "Sem data informada"}
			if coverage.Status == "ACTIVE" {
				row.Status = "Ativa"
			} else if coverage.Status == "INACTIVE" {
				row.Status = "Inativa"
			}
			if coverage.Start != nil {
				row.Start = a.stamp(*coverage.Start)
			}
			if coverage.End != nil {
				row.End = a.stamp(*coverage.End)
			}
			v.Warranty = append(v.Warranty, row)
		}

		if reader, ok := a.apple.Repo.(interface {
			AppleDeviceHistory(context.Context, string, int) ([]ab.Device, error)
		}); ok {
			v.DeviceHistory, err = reader.AppleDeviceHistory(r.Context(), v.Selected.D.ID, 50)
			if err != nil {
				return v, err
			}
		}
	}
	v.CanCancel = a.appleAllowed(r.Context(), s, ab.PermissionCampaignCancel)
	if v.Denominator > 0 {
		v.Percent = v.Compliant * 100 / v.Denominator
	}
	v.Versions, v.Models, v.Platforms, v.BlueprintCounts = chartRows(versions, v.Macs), chartRows(models, v.Total), chartRows(platforms, v.Total), chartRows(bps, v.Total)
	if v.Tab == "sync" {
		v.Runs, err = a.apple.Repo.SyncHistory(r.Context(), 100)
		if v.C.Enabled && len(v.Runs) > 0 && (v.Runs[0].State == "queued" || v.Runs[0].State == "running") {
			v.Refresh = 5
		}
	}
	if v.Tab == "audit" {
		v.Audits, err = a.apple.Repo.Audits(r.Context(), 200)
	}
	if err != nil {
		return v, err
	}
	if repo, ok := a.apple.Repo.(ab.CampaignRepository); ok {
		v.Campaigns, err = repo.AppleCampaigns(r.Context())
		if err != nil {
			return v, err
		}
		for _, c := range v.Campaigns {
			if c.State == campaign.StateRunning {
				v.ActiveCampaigns++
			}
		}
		if id, e := strconv.ParseInt(r.URL.Query().Get("campaign"), 10, 64); e == nil {
			for _, c := range v.Campaigns {
				if c.ID == id {
					cp := c
					v.Campaign = &cp
					var spec ab.CampaignSpec
					if json.Unmarshal(c.ProviderSpec, &spec) == nil {
						v.CampaignSpec = &spec
					}
					v.CampaignDevices, err = repo.AppleCampaignDevices(r.Context(), id)
				}
			}
		}
		if v.Tab == "updates" || v.Selected != nil {
			var at *time.Time
			v.Catalog, at, err = repo.AppleCatalog(r.Context())
			if at != nil {
				v.CatalogAt = a.stamp(*at)
			}
			v.LatestGlobal, v.LatestCompatible = "Não confirmada", "Não confirmada"
			if at != nil && a.now().Sub(*at) <= 48*time.Hour {
				for _, release := range v.Catalog {
					if release.Posting != nil && release.Posting.After(a.now()) || release.Expiration != nil && !release.Expiration.After(a.now()) {
						continue
					}
					if cmp, e := version.CompareDotted(release.Version, v.LatestGlobal); e != nil || cmp > 0 {
						v.LatestGlobal = release.Version
					}
					if v.Selected != nil && slices.Contains(release.Models, v.Selected.D.ModelID) {
						if cmp, e := version.CompareDotted(release.Version, v.LatestCompatible); e != nil || cmp > 0 {
							v.LatestCompatible = release.Version
						}
					}
				}
			}
		}
	}
	if err != nil {
		return v, err
	}
	if v.Tab == "campaigns" && v.CanCampaigns {
		o, e := a.deployOverview(r.Context())
		if e != nil {
			return v, e
		}
		v.Scope = scopeFormFrom(o, scopeInput{}, "")
	}
	if v.Tab == "devices" || v.Tab == "compliance" {
		v.Q, v.State, v.Sort = texto.Clip(strings.TrimSpace(r.URL.Query().Get("q")), 100), r.URL.Query().Get("state"), r.URL.Query().Get("sort")
		filtered := []appleDeviceRow{}
		for _, d := range v.Devices {
			if v.State != "" && d.D.Evaluation.Status != v.State {
				continue
			}
			if v.Q != "" && !strings.Contains(strings.ToLower(d.D.Name+" "+d.D.Serial+" "+d.D.Model+" "+d.D.Platform), strings.ToLower(v.Q)) {
				continue
			}
			filtered = append(filtered, d)
		}
		sort.SliceStable(filtered, func(i, j int) bool {
			switch v.Sort {
			case "version":
				cmp, err := version.CompareDotted(filtered[i].Version, filtered[j].Version)
				if err == nil {
					return cmp < 0
				}
				return filtered[i].Version < filtered[j].Version
			case "state":
				return filtered[i].Status < filtered[j].Status
			case "serial":
				return filtered[i].D.Serial < filtered[j].D.Serial
			}
			return strings.ToLower(filtered[i].D.Name) < strings.ToLower(filtered[j].D.Name)
		})
		page, _ := strconv.Atoi(r.URL.Query().Get("page"))
		page = min(max(1, page), max(1, (len(filtered)+99)/100))
		start := min((page-1)*100, len(filtered))
		end := min(start+100, len(filtered))
		q := r.URL.Query()
		if start > 0 {
			q.Set("page", strconv.Itoa(page-1))
			v.Prev = "/painel/apple?" + q.Encode()
		}
		if end < len(filtered) {
			q.Set("page", strconv.Itoa(page+1))
			v.Next = "/painel/apple?" + q.Encode()
		}
		v.Devices = filtered[start:end]
	}
	return v, nil
}

func (a *api) applePage(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	v, err := a.appleView(r, s)
	if err != nil {
		if errors.Is(err, ab.ErrForbidden) {
			http.Error(w, "Sem permissão para esta área.", http.StatusForbidden)
			return
		}
		v.Error = "Apple Business indisponível. Confira PostgreSQL e a configuração do servidor."
		a.render(w, r, http.StatusOK, "apple-business", v)
		return
	}
	if r.URL.Query().Has("saved") {
		v.Flash = "Operação registrada."
	}
	a.render(w, r, 200, "apple-business", v)
}

func (a *api) appleJSON(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	if a.apple == nil {
		writeError(w, 404, "apple_unavailable", "integração indisponível")
		return
	}
	if !a.appleAllowed(r.Context(), s, ab.PermissionInventory) {
		writeError(w, 403, "forbidden", "sem permissão de inventário Apple")
		return
	}
	c, err := a.apple.Repo.Integration(r.Context())
	if err != nil {
		a.internalError(w, r, "ler integração Apple", err)
		return
	}
	snapshot, err := a.apple.Repo.Snapshot(r.Context())
	if err != nil {
		a.internalError(w, r, "ler inventário Apple", err)
		return
	}
	for i := range snapshot.Devices {
		snapshot.Devices[i].Evaluation = ab.Evaluate(snapshot.Devices[i], c.Policy, a.now())
	}
	writeJSON(w, 200, struct {
		Integration ab.Integration `json:"integration"`
		Snapshot    ab.Snapshot    `json:"inventory"`
	}{c, snapshot})
}

func (a *api) appleCSV(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	if a.apple == nil {
		http.Error(w, "Integração indisponível", http.StatusNotFound)
		return
	}
	if !a.appleAllowed(r.Context(), s, ab.PermissionExport) || !a.appleAllowed(r.Context(), s, ab.PermissionInventory) {
		http.Error(w, "Sem permissão de exportação", http.StatusForbidden)
		return
	}
	c, err := a.apple.Repo.Integration(r.Context())
	if err != nil {
		a.internalError(w, r, "ler política Apple", err)
		return
	}
	snapshot, err := a.apple.Repo.Snapshot(r.Context())
	if err != nil {
		a.internalError(w, r, "exportar Apple", err)
		return
	}
	rows := [][]string{}
	for _, d := range snapshot.Devices {
		e := ab.Evaluate(d, c.Policy, a.now())
		ver, build, source, seen := "", "", "", ""
		if e.Evidence != nil {
			ver, build, source, seen = e.Evidence.Version, e.Evidence.Build, e.Evidence.Source, e.Evidence.ObservedAt.UTC().Format(time.RFC3339)
		}
		fv, fw := "Desconhecido", "Desconhecido"
		if e.Evidence != nil {
			fv, fw = appleBool(e.Evidence.FileVault), appleBool(e.Evidence.Firewall)
		}
		rows = append(rows, []string{d.ID, d.MachineID, d.OrgID, d.MDMID, d.Serial, d.Name, d.Model, d.ModelID, d.Platform, appleBool(d.Managed), ver, build, c.Policy.MinimumVersion, c.Policy.MinimumBuild, appleStateLabel(e.Status), strings.Join(e.Reasons, "; "), fv, fw, strings.Join(d.BlueprintIDs, ","), source, seen, d.SyncedAt.UTC().Format(time.RFC3339)})
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="apple-inventario-compliance.csv"`)
	w.Header().Set("Cache-Control", "no-store")
	_ = export.Table(w, []string{"id", "equipamento", "apple_id", "mdm_id", "serial", "nome", "modelo", "modelo_id", "plataforma", "mdm_ativo", "versao_instalada", "build_instalada", "minimo_institucional", "build_minima", "compliance_institucional", "motivos", "filevault", "firewall", "blueprints", "origem", "comunicacao_utc", "sincronizacao_utc"}, rows)
	if err := a.apple.Repo.Audit(r.Context(), ab.Audit{By: s.Username, Operation: "export_inventory", Result: "exported"}); err != nil {
		a.logger.Error("auditoria do Apple Business não gravada", "error", err, "request_id", RequestID(r.Context()))
	}
}

type appleActionInput struct {
	Until                       string          `json:"until"`
	Configuration               ab.Integration  `json:"configuration"`
	PEM                         string          `json:"private_key_pem"`
	WebhookSecret               string          `json:"webhook_secret"`
	Spec                        ab.CampaignSpec `json:"spec"`
	Hash                        string          `json:"preview_hash"`
	ID                          string          `json:"id"`
	Name, Description, Metadata string
	Authorized                  bool     `json:"authorized"`
	MachineID                   string   `json:"machine_id"`
	Username                    string   `json:"username"`
	Permissions                 []string `json:"permissions"`
	CampaignID                  int64    `json:"campaign_id"`
	State                       string   `json:"state"`
	DeviceIDs                   []string `json:"device_ids"`
	Mode                        string   `json:"mode"`
}

func intForm(r *http.Request, key string) int { n, _ := strconv.Atoi(r.FormValue(key)); return n }

func (a *api) appleReadInput(w http.ResponseWriter, r *http.Request) (appleActionInput, error) {
	var in appleActionInput
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if json.NewDecoder(r.Body).Decode(&in) != nil {
			return in, ab.UserError("Confira o formulário enviado.")
		}
		return in, nil
	}
	if err := r.ParseForm(); err != nil {
		return in, ab.UserError("formulário inválido ou muito grande")
	}
	in.Until = r.FormValue("until")
	in.ID, in.Name, in.Description, in.Metadata = r.FormValue("id"), r.FormValue("name"), r.FormValue("description"), r.FormValue("metadata")
	// A caixa de texto (textarea) conta cada quebra como um caractere no maxlength e manda CRLF (dois): com LF,
	// o texto que coube no formulário cabe no limite do servidor (o motivo, 400; a descrição, 4000).
	in.Description = strings.ReplaceAll(in.Description, "\r\n", "\n")
	in.Metadata = strings.ReplaceAll(in.Metadata, "\r\n", "\n")
	in.Authorized = r.FormValue("authorized") == "1"
	in.PEM, in.WebhookSecret = r.FormValue("private_key_pem"), r.FormValue("webhook_secret")
	in.Hash = r.FormValue("preview_hash")
	in.MachineID = r.FormValue("machine_id")
	in.Username = r.FormValue("username")
	in.Permissions = r.Form["permission"]
	in.CampaignID, _ = strconv.ParseInt(r.FormValue("campaign_id"), 10, 64)
	in.State = r.FormValue("state")
	in.DeviceIDs = r.Form["device_id"]
	in.Mode = r.FormValue("mode")
	if r.PathValue("op") == "save" {
		c := ab.DefaultIntegration()
		c.Revision, _ = strconv.ParseInt(r.FormValue("revision"), 10, 64)
		c.Enabled = r.FormValue("enabled") == "1"
		c.Name = r.FormValue("name")
		c.ClientID = r.FormValue("client_id")
		c.KeyID = r.FormValue("key_id")
		c.SyncMinutes = intForm(r, "sync_minutes")
		c.TimeoutSeconds = intForm(r, "timeout_seconds")
		c.Concurrent = intForm(r, "concurrent")
		c.Automatic = r.FormValue("automatic") == "1"
		c.BlueprintsEnabled = r.FormValue("blueprints_enabled") == "1"
		c.CampaignsEnabled = r.FormValue("campaigns_enabled") == "1"
		c.ReadOnly = r.FormValue("read_only") == "1"
		c.Policy = ab.CompliancePolicy{MinimumVersion: r.FormValue("minimum_version"), MinimumBuild: r.FormValue("minimum_build"), MaxAgeHours: intForm(r, "max_age_hours"), RequireFileVault: r.FormValue("require_filevault") == "1", RequireFirewall: r.FormValue("require_firewall") == "1"}
		in.Configuration = c
	}
	if raw := r.FormValue("spec"); raw != "" {
		if err := json.Unmarshal([]byte(raw), &in.Spec); err != nil {
			return in, ab.UserError("prévia inválida")
		}
	}
	if r.PathValue("op") == "campaign_preview" && r.FormValue("spec") == "" {
		start, e := time.ParseInLocation("2006-01-02T15:04", r.FormValue("starts_at"), a.panelLocation())
		if e != nil {
			return in, ab.UserError("início inválido")
		}
		deadline, e := time.ParseInLocation("2006-01-02T15:04", r.FormValue("deadline"), a.panelLocation())
		if e != nil {
			return in, ab.UserError("prazo inválido")
		}
		in.Spec = ab.CampaignSpec{Name: in.Name, BlueprintID: r.FormValue("blueprint_id"), MinimumVersion: r.FormValue("minimum_version"), MinimumBuild: r.FormValue("minimum_build"), StartsAt: start.UTC(), Deadline: deadline.UTC(), DeviceIDs: r.Form["device_id"], PilotIDs: r.Form["pilot_id"], ExceptionIDs: r.Form["exception_id"], BatchSize: intForm(r, "batch_size"), ObserveHours: intForm(r, "observe_hours")}
		if err := a.appleResolveSelection(r, &in.Spec); err != nil {
			return in, err
		}
	}
	return in, nil
}

func (a *api) appleResolveSelection(r *http.Request, spec *ab.CampaignSpec) error {
	if !r.Form.Has("todos") && len(r.Form["predio"]) == 0 && len(r.Form["andar"]) == 0 {
		return nil
	}
	snapshot, err := a.apple.Repo.Snapshot(r.Context())
	if err != nil {
		return err
	}
	selected := map[string]bool{}
	for _, id := range spec.DeviceIDs {
		selected[id] = true
	}
	if r.Form.Has("todos") || len(r.Form["predio"])+len(r.Form["andar"]) > 0 {
		o, e := a.deployOverview(r.Context())
		if e != nil {
			return e
		}
		// Reuse the location planner so conflicting/unresolved locations retain the
		// same semantics as the existing campaign form.
		sel, problem := selectionFrom(o, readScopeInput(r.Form))
		if problem != "" {
			return ab.UserError(problem)
		}
		scope, targets, problem := planScope(o, sel)
		if problem != "" {
			return ab.UserError(problem)
		}
		for _, t := range targets {
			for _, d := range snapshot.Devices {
				if t.MachineID == d.MachineID {
					selected[d.ID] = true
					if t.Stage == 0 && scope.Pilot != nil {
						spec.PilotIDs = append(spec.PilotIDs, d.ID)
					}
				}
			}
		}
		spec.Selection += "; prédios/andares resolvidos pelo planejador do PatchD"
	}
	spec.DeviceIDs = nil
	for id := range selected {
		spec.DeviceIDs = append(spec.DeviceIDs, id)
	}
	slices.Sort(spec.DeviceIDs)
	return nil
}

func (a *api) appleDoAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	if a.apple == nil {
		http.Error(w, "Apple Business exige PostgreSQL.", http.StatusNotFound)
		return
	}
	in, err := a.appleReadInput(w, r)
	op := r.PathValue("op")
	if !strings.HasPrefix(r.URL.Path, "/api/") {
		q := r.URL.Query()
		q.Set("tab", appleOperationTab(op))
		if (op == "exception" || op == "link") && ab.ValidID(in.ID) {
			q.Set("device", in.ID)
		}
		r.URL.RawQuery = q.Encode()
	}
	var result any
	run := op
	if err != nil {
		run = ""
	}
	switch run {
	case "": // o formulário não serve, e err diz por quê
	case "save":
		err = a.apple.SaveConfiguration(r.Context(), in.Configuration, []byte(in.PEM), []byte(in.WebhookSecret), s.Username)
	case "disable":
		var c ab.Integration
		c, err = a.apple.Repo.Integration(r.Context())
		if err == nil {
			c.Enabled = false
			err = a.apple.SaveConfiguration(r.Context(), c, nil, nil, s.Username)
		}
	case "test":
		result, err = a.apple.TestConnection(r.Context(), s.Username)
	case "sync":
		err = a.apple.RequestSync(r.Context(), s.Username)
	case "authorize":
		err = a.apple.Repo.AuthorizeBlueprint(r.Context(), in.ID, in.Authorized, in.Metadata, s.Username)
	case "exception":
		writer, ok := a.apple.Repo.(interface {
			SetAppleException(context.Context, string, string, *time.Time, string) error
		})
		if !ok {
			err = ab.ErrForbidden
			break
		}
		var until *time.Time
		if in.State != "remove" {
			parsed, e := time.ParseInLocation("2006-01-02T15:04", in.Until, a.panelLocation())
			if e != nil {
				err = ab.ErrConflict
				break
			}
			until = &parsed
		}
		err = writer.SetAppleException(r.Context(), in.ID, in.Description, until, s.Username)
	case "permissions":
		if s.Role != panel.RoleAdmin {
			err = ab.ErrForbidden
		} else {
			err = a.apple.Repo.SetPermissions(r.Context(), in.Username, in.Permissions, s.Username)
		}
	case "link":
		err = a.apple.Repo.LinkDevice(r.Context(), in.ID, in.MachineID, s.Username)
	case "blueprint_create", "blueprint_edit":
		result, err = a.apple.SaveBlueprint(r.Context(), in.ID, in.Name, in.Description, in.Authorized, s.Username)
	case "campaign_preview":
		var p ab.Preview
		p, err = a.apple.PreviewCampaign(r.Context(), in.Spec)
		result = p
		if err == nil && !strings.HasPrefix(r.URL.Path, "/api/") {
			v, e := a.appleView(r, s)
			if e != nil {
				err = e
				break
			}
			v.Tab = "campaigns"
			v.Preview = &p
			raw, _ := json.Marshal(in.Spec)
			v.SpecJSON = string(raw)
			a.render(w, r, 200, "apple-business", v)
			return
		}
	case "campaign_create":
		if !a.appleAllowed(r.Context(), s, ab.PermissionCampaignCreate) {
			err = ab.ErrForbidden
			break
		}
		var id int64
		id, err = a.apple.CreateCampaign(r.Context(), in.Spec, in.Hash, s.Username)
		result = map[string]any{"campaign_id": id}
		if err == nil && !strings.HasPrefix(r.URL.Path, "/api/") {
			http.Redirect(w, r, fmt.Sprintf("/painel/apple?tab=campaigns&campaign=%d", id), http.StatusSeeOther)
			return
		}
	case "campaign_change":
		if in.State == campaign.StateCanceled && !a.appleAllowed(r.Context(), s, ab.PermissionCampaignCancel) {
			err = ab.ErrForbidden
			break
		}
		repo, ok := a.apple.Repo.(ab.CampaignRepository)
		if !ok {
			err = ab.ErrForbidden
			break
		}
		var list []campaign.Campaign
		list, err = repo.AppleCampaigns(r.Context())
		if err != nil {
			break
		}
		found := false
		for _, c := range list {
			if c.ID == in.CampaignID {
				found = true
				if c.Finished() || in.State != campaign.StateRunning && in.State != campaign.StatePaused && in.State != campaign.StateCanceled {
					err = ab.ErrConflict
					break
				}
				err = repo.ChangeAppleCampaign(r.Context(), c.ID, c.State, in.State, s.Username)
			}
		}
		if !found {
			err = ab.UserError("campanha não encontrada")
		}
	case "association_preview", "association_execute":
		result, err = a.apple.Associate(r.Context(), in.ID, in.DeviceIDs, in.Mode, in.Hash, op == "association_execute", s.Username)
	default:
		err = ab.UserError("operação desconhecida")
	}
	if err != nil {
		status := 400
		if errors.Is(err, ab.ErrForbidden) {
			status = 403
		}
		if errors.Is(err, ab.ErrReadOnly) || errors.Is(err, ab.ErrConflict) || errors.Is(err, ab.ErrBusy) {
			status = 409
		}
		if !ab.Refused(err) { // o banco ou a rede: não é culpa do formulário
			status = 500
			a.logger.Error("operação do Apple Business falhou", "error", err, "op", op, "request_id", RequestID(r.Context()))
		}
		// Domain validation errors are safe; database/transport failures are not echoed.
		message := ab.PublicMessage(err)
		if errors.Is(err, ab.ErrForbidden) || errors.Is(err, ab.ErrReadOnly) || errors.Is(err, ab.ErrConflict) || errors.Is(err, ab.ErrBusy) {
			message = err.Error()
		}
		if strings.HasPrefix(r.URL.Path, "/api/") {
			writeError(w, status, "apple_operation_failed", message)
			return
		}
		v, e := a.appleView(r, s)
		if e != nil {
			v = applePageView{stamp: a.stamp, pageBase: a.baseFor(r.Context(), s, "Apple Business", "apple")}
		}
		v.Error = message
		a.render(w, r, status, "apple-business", v)
		return
	}
	if strings.HasPrefix(r.URL.Path, "/api/") {
		if result == nil {
			result = map[string]string{"status": "registrado"}
		}
		writeJSON(w, 200, result)
		return
	}
	if result != nil {
		v, e := a.appleView(r, s)
		if e != nil {
			http.Error(w, "Operação registrada; recarregue a página.", 200)
			return
		}
		if m, ok := result.(map[string]string); ok {
			v.Result = m
		}
		if p, ok := result.(ab.AssociationPreview); ok {
			v.Association = &p
		}
		v.Flash = "Operação registrada."
		a.render(w, r, 200, "apple-business", v)
		return
	}
	http.Redirect(w, r, appleHref(appleOperationTab(op), url.Values{"saved": {"1"}}), http.StatusSeeOther)
}

func appleHref(tab string, values url.Values) string {
	if values == nil {
		values = url.Values{}
	}
	values.Set("tab", tab)
	return "/painel/apple?" + values.Encode()
}
