package api

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"net/netip"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/descoberta"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
)

// Os vizinhos (docs/vizinhos.md): as máquinas que os agentes veem em volta, na mesma rede,
// sem o agente. Aparecem em Descoberta de rede, por rede, com os comandos de
// instalação; o admin inclui a faixa na descoberta do servidor ou pede a varredura da rede de
// uma máquina (job vizinhos).

// NeighborsKey: o interruptor dos vizinhos (Configuração › Parâmetros). Vem desligado.
const NeighborsKey = "PATCHD_VIZINHOS"

// neighborsJobTTL: a varredura que a máquina não pega nesse tempo expira.
const neighborsJobTTL = 30 * time.Minute

func (a *api) neighborsOn() bool { return a.params != nil && a.params.Value(NeighborsKey) == "1" }

type neighborSeen struct{ ID, Name string }

type neighborRow struct {
	IP, Name, MAC, OSLabel, Ports, Seen, Source string
	SeenBy                                      []neighborSeen
	Hints                                       []hintRow
	SeenAt                                      time.Time
	deviceInfo                                  // o que é (devclass.go)
	powerInfo                                   // está ligado? (netwatch.go)
}

type neighborSubnet struct {
	Prefix     string
	Rows       []neighborRow
	Registered bool   // a faixa já está na descoberta do servidor
	SweepID    string // a máquina com o agente que pode varrer a rede ("" se nenhuma)
	SweepName  string
}

type neighborsView struct {
	On       bool
	Subnets  []neighborSubnet
	Total    int // os sem agente
	Others   int // destes, os que não são computador (impressora, rede, câmera...): fora da instalação
	Known    int // os vistos que já têm o agente
	Machines int // as máquinas que informaram
}

// neighborsView monta o cartão (nil: desligado e sem nada informado).
func (a *api) neighborsView(ctx context.Context, ranges []string) (*neighborsView, error) {
	on := a.neighborsOn()
	reports, err := a.store.NeighborReports(ctx)
	if err != nil {
		return nil, err
	}
	if !on && len(reports) == 0 {
		return nil, nil
	}
	v := &neighborsView{On: on, Machines: len(reports)}
	if len(reports) == 0 {
		return v, nil
	}
	fleet, err := a.fleet(ctx)
	if err != nil {
		return nil, err
	}
	names, _ := a.machineNames(ctx)
	labels, err := a.store.DeviceLabels(ctx)
	if err != nil {
		return nil, err
	}
	capable, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityNeighbors)
	if err != nil {
		return nil, err
	}
	nameOf := func(id string) string {
		if n := names[id]; n != "" {
			return n
		}
		return id
	}
	type agg struct {
		n      protocol.Neighbor
		seenBy []neighborSeen
	}
	// De cada vizinho, o sinal mais novo diz se ele tem o agente: centenas de máquinas veem o mesmo.
	type identity struct{ ip, mac, name, said string }
	identify := func(n protocol.Neighbor) identity {
		k := identity{ip: n.IP, mac: n.MAC, name: n.Name}
		if n.Detail != nil {
			k.said = n.Detail.NetBIOS
		}
		return k
	}
	latest := map[identity]protocol.Neighbor{}
	for _, list := range reports {
		for _, n := range list {
			if k := identify(n); n.Check() == nil && !n.SeenAt.Before(latest[k].SeenAt) {
				latest[k] = n
			}
		}
	}
	owned := make(map[identity]bool, len(latest))
	for k, n := range latest {
		_, owned[k] = fleet.Owner(neighborSighting(n, classify(neighborInput(n), n.IP, labels)))
	}
	byIP := map[string]*agg{}
	known := map[string]bool{}
	sweepers := map[string]string{} // rede → máquina que pode varrer
	reporters := slices.Sorted(func(yield func(string) bool) {
		for id := range reports {
			if !yield(id) {
				return
			}
		}
	})
	for _, id := range reporters {
		for _, n := range reports[id] {
			ip, err := netip.ParseAddr(n.IP)
			if err != nil || n.Check() != nil {
				continue
			}
			if owned[identify(n)] {
				known[n.IP] = true // o mesmo IP visto por duas máquinas conta uma vez
				continue
			}
			subnet := netip.PrefixFrom(ip, 24).Masked().String()
			if _, ok := slices.BinarySearch(capable, id); ok && sweepers[subnet] == "" {
				sweepers[subnet] = id
			}
			g := byIP[n.IP]
			if g == nil {
				g = &agg{n: n}
				byIP[n.IP] = g
			} else if n.SeenAt.After(g.n.SeenAt) {
				p := newerPing(n, g.n)
				g.n, g.n.Ping = n, p
			} else {
				g.n.Ping = newerPing(g.n, n)
			}
			g.seenBy = append(g.seenBy, neighborSeen{ID: id, Name: nameOf(id)})
		}
	}
	v.Known = len(known)
	subnets := map[string]*neighborSubnet{}
	for ipText, g := range byIP {
		ip := netip.MustParseAddr(ipText)
		prefix := netip.PrefixFrom(ip, 24).Masked().String()
		sn := subnets[prefix]
		if sn == nil {
			sn = &neighborSubnet{Prefix: prefix, Registered: slices.Contains(ranges, prefix), SweepID: sweepers[prefix]}
			if sn.SweepID != "" {
				sn.SweepName = nameOf(sn.SweepID)
			}
			subnets[prefix] = sn
		}
		dev := classify(neighborInput(g.n), ipText, labels)
		name := neighborSighting(g.n, dev).Name // o que ele diz de si, antes do nome do DNS, que pode ser do dono anterior do endereço
		row := neighborRow{IP: ipText, Name: name, MAC: g.n.MAC, OSLabel: dev.KindLabel, Ports: descoberta.PortsText(g.n.Ports),
			SeenAt: g.n.SeenAt, Seen: a.stamp(g.n.SeenAt), Source: "tabela ARP", SeenBy: g.seenBy, deviceInfo: dev, powerInfo: a.powerOf(g.n.Ping, dev)}
		switch g.n.Source {
		case protocol.NeighborSweep:
			row.Source = "varredura"
		case protocol.NeighborWatch:
			row.Source = "vigia da rede"
		}
		if dev.Installable {
			for _, h := range descoberta.InstallHints(ipText, name, installOS(dev.Kind, g.n.Ports)) {
				row.Hints = append(row.Hints, hintRow{Label: h.Label, Command: h.Command, Note: h.Note})
			}
		} else {
			v.Others++
		}
		sn.Rows = append(sn.Rows, row)
		v.Total++
	}
	for _, sn := range subnets {
		slices.SortFunc(sn.Rows, func(x, y neighborRow) int {
			return netip.MustParseAddr(x.IP).Compare(netip.MustParseAddr(y.IP))
		})
		v.Subnets = append(v.Subnets, *sn)
	}
	slices.SortFunc(v.Subnets, func(x, y neighborSubnet) int {
		return netip.MustParsePrefix(x.Prefix).Addr().Compare(netip.MustParsePrefix(y.Prefix).Addr())
	})
	return v, nil
}

// neighborsSweepAction: POST /painel/descoberta/vizinhos/varrer (maquina=ID). A varredura da
// rede de uma máquina: um job assinado, com auditoria.
func (a *api) neighborsSweepAction(w http.ResponseWriter, r *http.Request, s panel.Session) {
	back := func(q string) { http.Redirect(w, r, "/painel/descoberta?"+q+"#vizinhos", http.StatusSeeOther) }
	id := r.PostFormValue("maquina")
	if !machineIDPattern.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	switch {
	case !a.neighborsOn():
		back("erro=vizinhos-desligado")
		return
	case a.jobKey == nil:
		back("erro=vizinhos-sem-chave")
		return
	}
	caps, err := a.store.MachineCapabilities(r.Context(), id)
	if err != nil {
		a.internalError(w, r, "ler as capacidades da máquina", err)
		return
	}
	if !slices.Contains(caps, protocol.CapabilityNeighbors) {
		back("erro=vizinhos-agente")
		return
	}
	// Pelo relé, a máquina está fora da rede (em casa, num hotel): a rede em volta dela não é da
	// instituição. O agente novo recusa sozinho; o anterior varreria (docs/vizinhos.md, D7).
	if relay, err := a.store.CheckinRelay(r.Context(), id); err != nil {
		a.internalError(w, r, "ler por onde a máquina fala", err)
		return
	} else if relay != nil && *relay {
		back("erro=vizinhos-fora-da-rede")
		return
	}
	if open, err := a.openJob(r.Context(), id, jobs.TypeNeighbors); err != nil {
		a.internalError(w, r, "conferir pedidos em aberto", err)
		return
	} else if open > 0 {
		back("vizinhos=varrendo")
		return
	}
	rec, err := jobs.Issue(r.Context(), a.store, a.jobKey, jobs.Request{MachineID: id, Type: jobs.TypeNeighbors, TTL: neighborsJobTTL, By: s.Username}, a.now())
	switch {
	case errors.Is(err, jobs.ErrMachineUnavailable):
		back("erro=vizinhos-indisponivel")
		return
	case err != nil:
		a.internalError(w, r, "criar o pedido de varredura", err)
		return
	}
	a.audit(r, s, "vizinhos.varrer", id, fmt.Sprintf("varrer a rede da máquina (até 1.024 endereços em volta dela), job %d", rec.ID))
	back("vizinhos=varrendo")
}

// neighborsFlash: as mensagens dos vizinhos na página da descoberta.
func neighborsFlash(q string, b *pageBase) {
	switch q {
	case "varrendo":
		b.Flash = "Varredura pedida: a máquina varre a rede dela no próximo contato (em segundos, com o canal em tempo real) e manda os vizinhos logo depois. Atualize a página em um minuto."
	case "vizinhos-desligado":
		b.Error = "Os vizinhos estão desligados (Configuração › Parâmetros › Agentes › Vizinhos na rede)."
	case "vizinhos-sem-chave":
		b.Error = "O servidor está sem a chave de jobs: a varredura não sai."
	case "vizinhos-agente":
		b.Error = "O agente dessa máquina ainda não varre a rede: atualize o agente."
	case "vizinhos-indisponivel":
		b.Error = "A máquina não está disponível para pedidos (aposentada)."
	case "vizinhos-fora-da-rede":
		b.Error = "A máquina está fora da rede (fala com o servidor pelo relé): a rede em volta dela não é da instituição, e a varredura não sai. Peça a uma máquina que esteja na rede."
	}
}

// neighborsCard: o cartão Vizinhos na página da máquina (nil: desligado ou não admin).
type neighborsCard struct {
	MachineID string
	Count     int
	Checked   string
	CanSweep  bool
	Why       string
}

func (a *api) neighborsMachineCard(ctx context.Context, id string, admin bool) (*neighborsCard, error) {
	if !admin || !a.neighborsOn() {
		return nil, nil
	}
	v := &neighborsCard{MachineID: id}
	hs, ok, err := a.store.HostState(ctx, id)
	if err != nil {
		return nil, err
	}
	if ok && hs.State != nil {
		v.Count = len(hs.State.Neighbors)
		if !hs.ReceivedAt.IsZero() {
			v.Checked = a.stamp(hs.ReceivedAt)
		}
	}
	caps, err := a.store.MachineCapabilities(ctx, id)
	if err != nil {
		return nil, err
	}
	relay, err := a.store.CheckinRelay(ctx, id)
	if err != nil {
		return nil, err
	}
	switch {
	case a.jobKey == nil:
		v.Why = "o servidor está sem a chave de jobs"
	case !slices.Contains(caps, protocol.CapabilityNeighbors):
		v.Why = "o agente desta máquina ainda não varre a rede (atualize o agente)"
	case relay != nil && *relay:
		v.Why = "a máquina está fora da rede (fala com o servidor pelo relé): a rede em volta dela não é da instituição"
	default:
		v.CanSweep = true
	}
	return v, nil
}

var _ = template.Must(pages.New("vizinho-ligado").Parse(`{{if .Power}}<small class="descoberta-linha ligado-{{.Power}}">{{.PowerLabel}}</small>{{end}}`))

var _ = template.Must(pages.New("vizinhos").Parse(`{{with .}}<div class="card" id="vizinhos"><div class="card-cab"><h2>Vizinhos vistos pelos agentes</h2><span class="muted">{{if .On}}{{.Total}} sem agente{{if .Known}} · {{.Known}} já com agente{{end}} · informados por {{.Machines}} máquina(s){{else}}desligado{{end}}</span></div>
{{if not .On}}<p class="muted">Desligado: as máquinas não mandam mais os vizinhos (a lista abaixo é a última que mandaram). Liga em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros</a> (Vizinhos na rede).</p>{{end}}
<p class="muted">Cada agente conta quem está em volta dele: a tabela ARP da máquina (sem tráfego a mais), sondada nas portas 445, 3389, 5986 e 22. Aparecem também as redes que o servidor não alcança. Para achar quem ainda não conversou com a máquina, use <strong>Varrer a rede</strong> (docs/vizinhos.md).</p>
{{range .Subnets}}<h3>{{.Prefix}} <span class="muted">· {{len .Rows}} sem agente</span></h3>
<div class="acoes vizinhos-acoes">{{if .Registered}}<span class="muted">Faixa já na descoberta do servidor.</span>{{else}}<form method="post" action="/painel/descoberta/faixas"><input type="hidden" name="faixa" value="{{.Prefix}}"><input type="hidden" name="nota" value="vizinhos vistos pelos agentes"><button type="submit">Incluir a faixa na descoberta</button></form>{{end}}
{{if .SweepID}}<form method="post" action="/painel/descoberta/vizinhos/varrer"><input type="hidden" name="maquina" value="{{.SweepID}}"><button type="submit">Varrer a rede</button> <span class="muted">por {{.SweepName}}</span></form>{{end}}</div>
<details class="descoberta-ajuda"><summary>Ver os {{len .Rows}} endereços desta rede</summary><div class="tabela"><table><thead><tr><th>IP</th><th>Nome</th><th>MAC</th><th>Tipo</th><th>Portas</th><th>Visto por</th><th>Quando</th><th></th></tr></thead>
<tbody>{{range .Rows}}<tr><td><code>{{.IP}}</code></td><td>{{if .Name}}{{.Name}}{{else}}<span class="muted">—</span>{{end}}</td><td>{{if .MAC}}<code>{{.MAC}}</code>{{else}}<span class="muted">—</span>{{end}}</td><td>{{.KindLabel}}{{if .Manual}} <span class="tipo-conf manual">etiqueta</span>{{else if .Vendor}}<small class="descoberta-linha muted">{{.Vendor}}</small>{{end}}{{template "vizinho-ligado" .}}</td><td>{{if .Ports}}{{.Ports}}{{else}}<span class="muted">nenhuma</span>{{end}}</td>
<td>{{range $i, $m := .SeenBy}}{{if $i}}, {{end}}<a href="/painel/maquinas/{{$m.ID}}">{{$m.Name}}</a>{{end}}</td><td>{{.Seen}} <span class="muted">({{.Source}})</span></td>
<td>{{if .Installable}}<details class="host"><summary>Instalar</summary>{{range .Hints}}<div class="metodo"><p class="rot-metodo">{{.Label}}</p><pre class="comando">{{.Command}}</pre><p class="muted nota">{{.Note}}</p></div>{{end}}</details>{{else}}<span class="muted">sem agente</span>{{end}}</td></tr>{{end}}</tbody></table></div></details>
{{else}}{{if .On}}<p class="vazio">Nenhum vizinho sem agente por enquanto. Os agentes mandam a lista a cada poucas horas; para uma rede inteira, use Varrer a rede na página de uma máquina dela.</p>{{end}}{{end}}
<p class="muted">"Tipo" é um palpite pelo fabricante do MAC, pelas portas e, nos agentes novos, pelo que o equipamento diz de si; o motivo e a etiqueta manual ficam na visão geral (Ver detalhes). Impressoras, equipamentos de rede, câmeras e celulares ficam fora da instalação. Para instalar: os comandos de cada um, ou <strong>Incluir a faixa na descoberta</strong>, para a instalação automática pelo servidor (se ele alcança a rede e a credencial está cadastrada).</p></div>{{end}}`))

var _ = template.Must(pages.New("vizinhos-maquina").Parse(`{{with .}}<div class="card" id="vizinhos"><div class="card-cab"><h2>Vizinhos na rede</h2><span class="muted">{{.Count}} vizinho(s) informado(s){{if .Checked}} · {{.Checked}}{{end}}</span></div>
<p class="muted">As máquinas em volta desta, na mesma rede. As que ainda não têm o agente aparecem em <a href="/painel/descoberta#resultados">Descoberta de rede</a>, com os comandos de instalação.</p>
{{if .CanSweep}}<form class="acao" method="post" action="/painel/descoberta/vizinhos/varrer"><input type="hidden" name="maquina" value="{{.MachineID}}"><button type="submit">Varrer a rede desta máquina</button> <span class="muted">até 1.024 endereços em volta dela, nas portas 445, 3389, 5986 e 22; fica na auditoria. Avise a equipe de rede antes de varrer redes grandes.</span></form>
{{else}}<p class="muted">Varredura indisponível: {{.Why}}.</p>{{end}}</div>{{end}}`))

// neighborsCSS: os botões de cada rede lado a lado.
const neighborsCSS = `
.ligado-ligado{color:#236048;font-weight:600}.ligado-placa{color:#7a5200}.ligado-antes{color:var(--muted)}
.vizinhos-acoes{display:flex;gap:.8rem;flex-wrap:wrap;align-items:center;margin:.4rem 0 .6rem}.vizinhos-acoes form{margin:0;display:flex;gap:.4rem;align-items:center}
.vigia-sugestoes{margin:.3rem 0 0;padding-left:1.1rem}#vigias td{vertical-align:top}#vigias table{min-width:46rem}
#vigias h3,#vizinhos h3{margin:1.2rem 0 .2rem;font-size:1rem}
`
