package api

import (
	"cmp"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/devclass"
)

// Observations are grouped by address, not merged into inventory identities.
// Each source keeps its own timestamp; an observation does not prove availability.
type discoveryObservation struct {
	IP, Name, MAC, OSLabel, Ports      string
	Source, Network                    string
	ServerSeen, AgentSeen, AgentMethod string
	SeenAt                             time.Time
	SeenBy                             []neighborSeen
	Hints                              []hintRow
	deviceInfo                         // o que é (devclass.go)
	powerInfo                          // está ligado? (netwatch.go)

	ServerSeenAt, AgentSeenAt time.Time
}

type discoveryOverview struct {
	Rows                                                   []discoveryObservation
	Networks                                               []string
	Total, Both, Reporters, Matched, Page, Pages, From, To int
	Computers, Others                                      int // do total: os que aceitam o agente e os demais equipamentos
	Query, Source, Network, Sort, Error, Previous, Next    string
	Kind                                                   string // o filtro de tipo: "", "computadores", "outros" ou um devclass.Kind
	Kinds                                                  []kindChoice
	State                                                  string // o filtro de situação: "", powerOn ou powerCard
	On                                                     int    // do total: os que aceitam o agente e estão ligados
	Back                                                   string // esta página, para o formulário da etiqueta voltar a ela
	LabelFlash, LabelError                                 string // o resultado da etiqueta
	NeighborsOn                                            bool

	filteredRows []discoveryObservation
}

func (v discoveryOverview) ExportURL() string {
	return "/painel/descoberta.csv?" + url.Values{"q": {v.Query}, "origem": {v.Source}, "rede": {v.Network}, "ordem": {v.Sort}, "tipo": {v.Kind}, "situacao": {v.State}}.Encode()
}

func discoveryTab(q url.Values) string {
	switch q.Get("aba") {
	case "agentes", "servidor", "instalacao":
		return q.Get("aba")
	}
	return "geral"
}

func consolidateDiscovery(hosts []hostRow, neighbors *neighborsView, q url.Values) discoveryOverview {
	v := discoveryOverview{Query: strings.TrimSpace(q.Get("q")), Source: q.Get("origem"), Network: q.Get("rede"), Sort: q.Get("ordem"), Page: 1,
		Kind: q.Get("tipo"), Kinds: kindChoices(), State: q.Get("situacao")}
	if v.State != powerOn && v.State != powerCard {
		v.State = ""
	}
	switch q.Get("etiqueta") {
	case "gravada":
		v.LabelFlash = "Etiqueta gravada: o endereço passa a aparecer com o tipo escolhido."
	case "removida":
		v.LabelFlash = "Etiqueta removida: volta o palpite automático."
	case "erro":
		v.LabelError = "Etiqueta não gravada: escolha um tipo da lista e uma nota de até 80 caracteres."
	}
	byIP := map[string]*discoveryObservation{}
	for _, h := range hosts {
		ip, err := netip.ParseAddr(h.IP)
		if err != nil || !ip.Is4() {
			continue
		}
		byIP[h.IP] = &discoveryObservation{IP: h.IP, Name: h.Hostname, OSLabel: h.OSLabel, Ports: h.Ports,
			Source: "servidor", ServerSeen: h.LastSeen, ServerSeenAt: h.SeenAt, SeenAt: h.SeenAt, Hints: h.Hints, deviceInfo: h.deviceInfo}
	}
	if neighbors != nil {
		v.Reporters, v.NeighborsOn = neighbors.Machines, neighbors.On
		for _, subnet := range neighbors.Subnets {
			for _, n := range subnet.Rows {
				ip, err := netip.ParseAddr(n.IP)
				if err != nil || !ip.Is4() {
					continue
				}
				row := byIP[n.IP]
				if row == nil {
					row = &discoveryObservation{IP: n.IP, Source: "agentes"}
					byIP[n.IP] = row
				} else if row.ServerSeen != "" {
					row.Source = "ambos"
				}
				row.MAC, row.AgentSeen, row.AgentMethod = n.MAC, n.Seen, n.Source
				row.AgentSeenAt = n.SeenAt
				row.SeenBy = append(row.SeenBy, n.SeenBy...)
				if row.ServerSeen == "" || n.SeenAt.After(row.SeenAt) {
					row.Name, row.OSLabel, row.Ports, row.SeenAt, row.Hints = n.Name, n.OSLabel, n.Ports, n.SeenAt, n.Hints
				}
				// O tipo do agente vale mais que o do servidor: o agente vê o MAC (o fabricante) e,
				// no agente novo, o que o equipamento diz de si; a etiqueta manual vem junto.
				row.deviceInfo, row.powerInfo = n.deviceInfo, n.powerInfo
			}
		}
	}
	networks := map[string]bool{}
	var rows []discoveryObservation
	for _, row := range byIP {
		row.Network = netip.PrefixFrom(netip.MustParseAddr(row.IP), 24).Masked().String()
		networks[row.Network] = true
		if row.Source == "ambos" {
			v.Both++
		}
		if row.Installable {
			v.Computers++
			if row.Power == powerOn {
				v.On++
			}
		} else {
			v.Others++
		}
		slices.SortFunc(row.SeenBy, func(a, b neighborSeen) int { return strings.Compare(a.ID, b.ID) })
		row.SeenBy = slices.CompactFunc(row.SeenBy, func(a, b neighborSeen) bool { return a.ID == b.ID })
		rows = append(rows, *row)
	}
	v.Total = len(rows)
	for network := range networks {
		v.Networks = append(v.Networks, network)
	}
	slices.SortFunc(v.Networks, func(a, b string) int {
		return netip.MustParsePrefix(a).Addr().Compare(netip.MustParsePrefix(b).Addr())
	})
	if v.Source != "agentes" && v.Source != "servidor" && v.Source != "ambos" {
		v.Source = ""
	}
	if v.Sort != "nome" && v.Sort != "recente" && v.Sort != "tipo" {
		v.Sort = "ip"
	}
	if v.Kind != "computadores" && v.Kind != "outros" && v.Kind != "desconhecido" && (v.Kind == "" || !devclass.Valid(devclass.Kind(v.Kind))) {
		v.Kind = ""
	}
	var prefix netip.Prefix
	if v.Network != "" {
		var err error
		prefix, err = netip.ParsePrefix(v.Network)
		if err != nil || !prefix.Addr().Is4() {
			v.Error = "Informe uma rede IPv4 em CIDR, por exemplo 192.0.2.0/24."
		}
	}
	query := foldText(v.Query)
	rows = slices.DeleteFunc(rows, func(row discoveryObservation) bool {
		if v.Error != "" || (v.Source != "" && row.Source != v.Source) || (prefix.IsValid() && !prefix.Contains(netip.MustParseAddr(row.IP))) {
			return true
		}
		// Os ligados e os desligados são os que aceitam o agente: a impressora ligada não interessa a quem vai instalar.
		if v.State != "" && (row.Power != v.State || !row.Installable) {
			return true
		}
		switch v.Kind {
		case "":
		case "computadores":
			if !row.Installable {
				return true
			}
		case "outros":
			if row.Installable {
				return true
			}
		case "desconhecido":
			if row.Kind != devclass.Unknown {
				return true
			}
		default:
			if string(row.Kind) != v.Kind {
				return true
			}
		}
		text := row.IP + " " + row.Name + " " + row.MAC + " " + row.OSLabel + " " + row.KindLabel + " " + row.Vendor + " " + row.Detail + " " + row.LabelNote
		for _, reporter := range row.SeenBy {
			text += " " + reporter.Name + " " + reporter.ID
		}
		return !strings.Contains(foldText(text), query)
	})
	slices.SortFunc(rows, func(a, b discoveryObservation) int {
		var order int
		switch v.Sort {
		case "nome":
			order = strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
		case "recente":
			order = b.SeenAt.Compare(a.SeenAt)
		case "tipo":
			order = strings.Compare(a.KindLabel, b.KindLabel)
		}
		return cmp.Or(order, netip.MustParseAddr(a.IP).Compare(netip.MustParseAddr(b.IP)))
	})
	v.filteredRows = rows
	v.Matched = len(rows)
	v.Pages = max(1, (v.Matched+49)/50)
	if page, err := strconv.Atoi(q.Get("pagina")); err == nil {
		v.Page = min(v.Pages, max(1, page))
	}
	start := (v.Page - 1) * 50
	end := min(start+50, len(rows))
	v.Rows = rows[start:end]
	if len(rows) > 0 {
		v.From, v.To = start+1, end
	}
	link := func(page int) string {
		values := url.Values{"aba": {"geral"}, "q": {v.Query}, "origem": {v.Source}, "rede": {v.Network}, "ordem": {v.Sort}, "tipo": {v.Kind}, "situacao": {v.State}, "pagina": {strconv.Itoa(page)}}
		return "/painel/descoberta?" + values.Encode() + "#resultados"
	}
	v.Back = strings.TrimSuffix(link(v.Page), "#resultados")
	if v.Page > 1 {
		v.Previous = link(v.Page - 1)
	}
	if v.Page < v.Pages {
		v.Next = link(v.Page + 1)
	}
	return v
}
