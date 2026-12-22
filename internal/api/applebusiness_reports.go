package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/export"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

func (a *api) appleCampaignCSV(w http.ResponseWriter, r *http.Request) {
	s, _ := SessionFrom(r.Context())
	if a.apple == nil {
		http.NotFound(w, r)
		return
	}
	if !a.appleAllowed(r.Context(), s, ab.PermissionExport) || !a.appleAllowed(r.Context(), s, ab.PermissionCampaignCreate) {
		http.Error(w, "Sem permissão de exportação de campanhas Apple.", http.StatusForbidden)
		return
	}
	repo, ok := a.apple.Repo.(ab.CampaignRepository)
	if !ok {
		http.NotFound(w, r)
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		http.NotFound(w, r)
		return
	}
	list, err := repo.AppleCampaigns(r.Context())
	if err != nil {
		a.internalError(w, r, "ler campanhas Apple", err)
		return
	}
	var spec ab.CampaignSpec
	name, state := "", ""
	for _, cp := range list {
		if cp.ID == id {
			name, state = cp.Name, cp.State
			_ = json.Unmarshal(cp.ProviderSpec, &spec)
		}
	}
	if name == "" {
		http.NotFound(w, r)
		return
	}
	devices, err := repo.AppleCampaignDevices(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "exportar campanha Apple", err)
		return
	}
	rows := [][]string{}
	for _, d := range devices {
		version, build, source, observed := "", "", "", ""
		if d.Evidence != nil {
			version, build, source, observed = d.Evidence.Version, d.Evidence.Build, d.Evidence.Source, d.Evidence.ObservedAt.UTC().Format(time.RFC3339)
		}
		rows = append(rows, []string{fmt.Sprint(id), name, state, d.DeviceID, d.MachineID, d.Name, d.Serial, appleStateLabel(d.Status), d.Reason, strings.Join(d.OriginalBlueprints, ","), spec.BlueprintID, spec.MinimumVersion, spec.MinimumBuild, version, build, source, observed, spec.StartsAt.UTC().Format(time.RFC3339), spec.Deadline.UTC().Format(time.RFC3339), strconv.FormatBool(d.Pilot), strconv.FormatBool(d.Late)})
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="apple-campanha-%d.csv"`, id))
	w.Header().Set("Cache-Control", "no-store")
	_ = export.Table(w, []string{"campanha_id", "campanha", "campanha_estado", "dispositivo", "equipamento", "nome", "serial", "estado", "motivo", "blueprints_origem", "blueprint_destino", "versao_desejada", "build_desejada", "versao_instalada", "build_instalada", "origem_evidencia", "evidencia_utc", "inicio_utc", "prazo_utc", "piloto", "fora_do_prazo"}, rows)
	if err := a.apple.Repo.Audit(r.Context(), ab.Audit{By: s.Username, Operation: "export_campaign", CampaignID: id, Result: "exported"}); err != nil {
		a.logger.Error("auditoria do Apple Business não gravada", "error", err, "request_id", RequestID(r.Context()))
	}
}
