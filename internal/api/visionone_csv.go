package api

import (
	"bytes"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/export"
)

// The CSV uses the same cohort, filters and ordering as the device table, before
// pagination. It never fetches the Trend API and never exports the API token.
func (a *api) visionOneDevicesCSV(w http.ResponseWriter, r *http.Request) {
	db, ok := a.visionOneDB()
	if !ok {
		http.Error(w, "Integração indisponível", http.StatusNotFound)
		return
	}
	c, err := db.VisionOneConfig(r.Context())
	if err != nil {
		a.internalError(w, r, "ler configuração Trend", err)
		return
	}
	rows, err := a.loadV1Devices(r.Context(), db, c)
	if err != nil {
		a.internalError(w, r, "montar relatório de equipamentos Trend", err)
		return
	}
	q := parseV1DeviceQuery(r.URL.Query())
	rows = selectV1Devices(rows, q)
	data := make([][]string, 0, len(rows))
	stamp := func(at *time.Time) string {
		if at == nil {
			return ""
		}
		return at.UTC().Format(time.RFC3339)
	}
	now := a.now()
	for _, x := range rows {
		counts := [5]string{}
		if x.FindingsKnown {
			counts = [5]string{strconv.Itoa(x.CVEs), strconv.Itoa(x.Open), strconv.Itoa(x.High), strconv.Itoa(x.Unknown), strconv.FormatInt(x.Attempts, 10)}
		}
		connectionKnown, sensorKnown, componentKnown, isolationKnown := false, false, false, false
		for _, e := range x.Endpoints {
			connectionKnown = connectionKnown || e.EPPStatus == "on" || e.EPPStatus == "off" || e.EPPLastConnected != nil
			sensorKnown = sensorKnown || e.EDRStatus == "disabled" || e.EDRConnectivity == "disconnected" || (e.EDRStatus == "enabled" && e.EDRConnectivity == "connected")
			componentKnown = componentKnown || v1OneOf(e.EPPComponent, "latestVersion", "outdatedVersion")
			isolationKnown = isolationKnown || v1OneOf(e.Isolation, "on", "off")
		}
		flag := func(known, value bool) string {
			if !known {
				return ""
			}
			return strconv.FormatBool(value)
		}
		risk, group, services := "", "", "Sem coleta válida ou sem política de serviços"
		if x.HasRisk {
			risk = strconv.Itoa(x.Risk)
		}
		if x.InPatchD {
			group = strconv.Itoa(x.Ring)
		}
		if x.ServicesKnown {
			services = x.ServicesDetail
		}
		scope := "Fora do parque ativo do PatchD"
		if x.InPatchD {
			scope = "PatchD"
		}
		data = append(data, []string{x.MachineID, x.Name, x.IP, x.OS, x.Place, x.User, group, scope,
			x.Label, x.Reason, x.Action, strings.Join(x.Products, " | "), strings.Join(x.Versions, " | "), strings.Join(x.RawStatus, " | "),
			services, stamp(x.ServicesAt), flag(connectionKnown, x.Disconnected), flag(sensorKnown, x.SensorOff), flag(componentKnown, x.Outdated), flag(isolationKnown, x.Isolated),
			risk, counts[0], counts[1], counts[2], counts[3], counts[4],
			stamp(x.LastConnected), stamp(x.LastSeen), stamp(c.LastSync),
			v1SectionState(c, c.Status.Endpoints, now), v1SectionState(c, c.Status.CVEs, now), v1SectionState(c, c.Status.Risk, now), strings.Join(x.GUIDs, " | ")})
	}
	header := []string{"id_patchd", "computador", "ip", "sistema", "local", "usuario_conectado", "grupo_implantacao", "origem",
		"protecao", "evidencia", "acao_recomendada", "produtos", "versao_protecao", "status_epp_trend",
		"servicos_antivirus", "coleta_servicos_utc", "trend_desconectada", "sensor_inativo", "componentes_desatualizados", "isolado",
		"indice_risco_trend", "vulnerabilidades_observadas", "vulnerabilidades_abertas", "abertas_exploracao_alta", "mitigacao_desconhecida", "tentativas_observadas",
		"ultimo_contato_trend_utc", "ultimo_checkin_patchd_utc", "sincronizacao_utc", "dados_endpoints", "dados_vulnerabilidades", "dados_risco", "ids_endpoints_trend"}
	a.sendCSV(w, r, "patchd-trend-equipamentos-"+now.UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error { return export.Table(b, header, data) })
}
