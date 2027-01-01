package api

import (
	"bytes"
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/tasantiago/patchd/internal/export"
	"github.com/tasantiago/patchd/internal/panel"
)

// powerNames: a situação, no CSV.
var powerNames = map[string]string{powerOn: "ligado", powerCard: "só a placa de rede responde", powerWas: "respondeu antes"}

// discoveryCSV exports the full filtered result, before UI pagination. It uses
// stored observations only, with the same inventory correlation as the page.
func (a *api) discoveryCSV(w http.ResponseWriter, r *http.Request, s panel.Session) {
	w.Header().Set("Cache-Control", "no-store")
	ctx, cancel := context.WithTimeout(r.Context(), complianceTimeout)
	defer cancel()
	hosts, err := a.matchedDiscoveryHosts(ctx)
	if err != nil {
		a.internalError(w, r, "ler hosts para exportação da descoberta", err)
		return
	}
	labels, err := a.store.DeviceLabels(ctx)
	if err != nil {
		a.internalError(w, r, "ler as etiquetas para exportação da descoberta", err)
		return
	}
	neighbors, err := a.neighborsView(ctx, nil)
	if err != nil {
		a.internalError(w, r, "ler vizinhos para exportação da descoberta", err)
		return
	}
	v := consolidateDiscovery(a.discoveryHostRows(hosts, labels), neighbors, r.URL.Query())
	if v.Error != "" {
		http.Error(w, v.Error, http.StatusBadRequest)
		return
	}
	data := make([][]string, 0, len(v.filteredRows))
	for _, row := range v.filteredRows {
		names, ids := make([]string, 0, len(row.SeenBy)), make([]string, 0, len(row.SeenBy))
		for _, reporter := range row.SeenBy {
			names, ids = append(names, reporter.Name), append(ids, reporter.ID)
		}
		os := row.OSLabel
		if os == "" || os == "—" {
			os = "Desconhecido"
		}
		source := "Servidor"
		switch row.Source {
		case "agentes":
			source = "Agentes"
		case "ambos":
			source = "Servidor + agentes"
		}
		ttl := ""
		if row.TTL > 0 {
			ttl = strconv.Itoa(row.TTL)
		}
		data = append(data, []string{row.IP, row.Name, row.MAC, row.Network, os, row.Ports, source,
			export.When(row.ServerSeenAt), export.When(row.AgentSeenAt), row.AgentMethod,
			strings.Join(names, " | "), strings.Join(ids, " | "), strconv.FormatBool(v.NeighborsOn),
			row.Vendor, row.Confidence, strconv.FormatBool(row.Installable), row.LabelNote, powerNames[row.Power], ttl, export.When(row.PowerAt)})
	}
	header := []string{"ip", "nome", "mac_informado_pelos_agentes", "rede", "sistema_estimado", "portas", "origem",
		"visto_pelo_servidor_utc", "visto_pelos_agentes_utc", "metodo_agentes", "agentes_que_informaram", "ids_agentes", "coleta_vizinhos_habilitada",
		"fabricante", "confianca_do_tipo", "aceita_agente", "etiqueta", "situacao", "ttl", "respondeu_em_utc"}
	// adminAction passes the authenticated session as an argument; sendCSV uses
	// the request context to record the actor in the standard export audit.
	r = r.WithContext(context.WithValue(ctx, sessionKey{}, s))
	a.sendCSV(w, r, "patchd-descoberta-"+a.now().UTC().Format("20060102-1504")+".csv", len(data), func(b *bytes.Buffer) error {
		return export.Table(b, header, data)
	})
}
