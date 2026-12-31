package api

import (
	"cmp"
	"html/template"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
	"github.com/tasantiago/patchd/internal/texto"
)

// Servidores e VMs (docs/excecoes.md): os computadores que são serviço de alguém, numa lista à parte. Quem cuida deles não é quem cuida das mesas, e a BIOS da
// máquina virtual é a do servidor que a hospeda.

const (
	serversURL     = "/painel/servidores"
	serverVirtual  = "vm"
	serverPhysical = "fisico"
	serverSilent   = "sem-contato"
)

// serverLike: a máquina virtual, o servidor físico, e o que roda um sistema de servidor.
func serverLike(category, osName string, st *protocol.MachineState) bool {
	return category == "Virtual" || category == "Servidor" || strings.Contains(osName, "Windows Server") ||
		st != nil && st.Linux != nil && linuxDesktop(st.Linux) == "" && category != "Desktop" && category != "Notebook"
}

// hypervisor dá o nome de quem hospeda a VM, pelo que ela mostra no hardware.
func hypervisor(manufacturer, model string) string {
	hw := strings.ToLower(manufacturer + " " + model)
	for _, h := range [][2]string{{"vmware", "VMware"}, {"virtualbox", "VirtualBox"}, {"innotek", "VirtualBox"}, {"nutanix", "Nutanix"}, {"ovirt", "oVirt"}, {"openstack", "OpenStack"}, {"red hat", "KVM (Red Hat)"},
		{"qemu", "QEMU/KVM"}, {"kvm", "KVM"}, {"xen", "Xen"}, {"parallels", "Parallels"}, {"google", "Google Cloud"}, {"amazon", "Amazon EC2"}} {
		if strings.Contains(hw, h[0]) {
			return h[1]
		}
	}
	if strings.Contains(hw, "microsoft") {
		return "Hyper-V"
	}
	return "outro"
}

type serverRow struct {
	ID, Name, Kind, Host, OS, IP, Agent, Seen, Local string
	Online                                           bool
	BIOS, BIOSNote                                   string
}

type serversView struct {
	pageBase
	KPIs   []macKPI
	Rows   []serverRow
	Q      string
	Kind   string
	Total  int
	Filter bool
}

// serversPage: GET /painel/servidores (tipo, q).
func (a *api) serversPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	v := serversView{pageBase: a.base(r, "Servidores e VMs", "servidores"), Q: texto.Clip(strings.TrimSpace(q.Get("q")), maxSearchLen), Kind: q.Get("tipo")}
	if !slices.Contains([]string{serverVirtual, serverPhysical, serverSilent}, v.Kind) {
		v.Kind = ""
	}
	fleet, _, err := a.fleetLocations(r.Context())
	if a.canceled(r, err) {
		return
	}
	if err != nil {
		a.internalError(w, r, "listar os servidores", err)
		return
	}
	open, err := a.store.Exceptions(r.Context(), store.ExceptionFilter{Kind: store.ExceptionBIOS, Open: true, Limit: 5000})
	if err != nil {
		a.internalError(w, r, "ler as exceções", err)
		return
	}
	exempt := map[string]string{}
	for _, x := range open {
		exempt[x.MachineID] = x.Reason
	}
	now, needle, count := a.now(), foldText(v.Q), map[string]int{}
	for _, e := range fleet {
		if !e.Server {
			continue
		}
		v.Total++
		virtual := e.Category == "Virtual"
		row := serverRow{ID: e.ID, Name: cmp.Or(e.Name, short(e.ID)), OS: dash(e.OS), IP: dash(e.IP), Agent: e.Agent, Online: e.Online, Seen: ago(max(now.Sub(e.LastSeen), 0)), Local: texto.PlaceName(e.Loc.Building)}
		kind := serverPhysical
		if virtual {
			kind, row.Kind, row.Host, row.BIOS = serverVirtual, "Máquina virtual", hypervisor(e.Manufacturer, e.Model), "não se aplica"
		} else {
			row.Kind, row.Host, row.BIOS = "Servidor físico", texto.Model(e.Manufacturer, e.Model), "no controle"
			if why, ok := exempt[e.ID]; ok {
				row.BIOS, row.BIOSNote = "exceção", why
			}
		}
		count[kind]++
		if !e.Online {
			count[serverSilent]++
		}
		if v.Kind == serverSilent && e.Online || v.Kind != "" && v.Kind != serverSilent && v.Kind != kind || needle != "" &&
			!slices.ContainsFunc([]string{row.Name, row.Host, row.OS, row.IP, row.Local, e.Serial}, func(s string) bool { return strings.Contains(foldText(s), needle) }) {
			continue
		}
		v.Rows = append(v.Rows, row)
	}
	slices.SortStableFunc(v.Rows, func(x, y serverRow) int { return cmp.Or(compareText(x.Name, y.Name), cmp.Compare(x.ID, y.ID)) })
	for _, k := range []macKPI{{Label: "Máquinas virtuais", Sub: "a BIOS é a do servidor que as hospeda", N: count[serverVirtual], Href: serverVirtual},
		{Label: "Servidores físicos", Sub: "pelo chassi ou pelo sistema", N: count[serverPhysical], Href: serverPhysical},
		{Label: "Sem contato", Sub: "há mais de " + counted(int(onlineWithin/time.Hour), "hora", "horas"), Class: "v-laranja", N: count[serverSilent], Href: serverSilent}} {
		k.Active = v.Kind == k.Href
		if k.Active {
			k.Href = serversURL
		} else {
			k.Href = serversURL + "?" + url.Values{"tipo": {k.Href}}.Encode()
		}
		v.KPIs = append(v.KPIs, k)
	}
	v.Filter = v.Q != "" || v.Kind != ""
	a.render(w, r, http.StatusOK, "servidores", v)
}

func init() {
	template.Must(pages.New("servidores").Parse(`{{template "topo" .}}
<header class="painel-titulo"><span class="painel-simbolo">` + icServidores + `</span><div><h1>Servidores e VMs</h1>
<p>Servidores físicos, máquinas virtuais e computadores com sistema operacional de servidor.</p></div></header>
{{if .Total}}<ul class="kpis">{{range .KPIs}}<li><a class="kpi{{if .Active}} ativo{{end}}" href="{{.Href}}"><span class="kpi-rot">{{.Label}}</span><span class="kpi-val {{cor .Class .N}}">{{.N}}</span><span class="kpi-sub">{{.Sub}}</span></a></li>{{end}}</ul>
<div class="card" id="lista"><div class="card-cab"><h2>Equipamentos <span class="muted">({{len .Rows}})</span></h2>{{if .Admin}}<a class="btn" href="/painel/excecoes#bios">Gerenciar exceções da BIOS</a>{{end}}</div>
<form class="busca" method="get" action="/painel/servidores" role="search">{{if .Kind}}<input type="hidden" name="tipo" value="{{.Kind}}">{{end}}<input type="search" name="q" value="{{.Q}}" maxlength="100" placeholder="Nome, IP, sistema, hospedeiro" aria-label="buscar na lista"><button type="submit">Buscar</button>{{if .Filter}} <a href="/painel/servidores">Limpar</a>{{end}}</form>
{{if .Rows}}<div class="tabela"><table><thead><tr><th>Computador</th><th>Tipo</th><th>Sistema</th><th>IP</th><th>Agente</th><th>Contato</th><th>BIOS</th></tr></thead><tbody>
{{range .Rows}}<tr><td class="nowrap"><a href="/painel/maquinas/{{.ID}}"><b>{{.Name}}</b></a>{{if .Local}}<br><small class="muted">{{.Local}}</small>{{end}}</td><td>{{.Kind}}{{if .Host}}<br><small class="muted">{{.Host}}</small>{{end}}</td><td>{{.OS}}</td><td class="nowrap">{{.IP}}</td><td>{{.Agent}}</td><td class="nowrap">{{if .Online}}<span class="estado em_dia">online</span>{{else}}<span class="estado sem_dado_recente">offline</span>{{end}}<br><small class="muted">{{.Seen}}</small></td><td class="col-texto">{{.BIOS}}{{if .BIOSNote}}<br><small class="muted">{{.BIOSNote}}</small>{{end}}</td></tr>{{end}}</tbody></table></div>
{{else}}<p class="vazio"><strong>Nenhum equipamento para este filtro.</strong> <a href="/painel/servidores">Ver todos</a></p>{{end}}</div>
{{else}}<p class="vazio"><strong>Nenhum servidor no parque.</strong> Uma máquina virtual ou um servidor com o agente aparece aqui no primeiro inventário.</p>{{end}}
{{template "fim" .}}`))
}
