package api

import (
	"cmp"
	"context"
	"fmt"
	"html/template"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Quem vigia cada rede, e as que estão sem vigia (docs/vizinhos.md, "Está ligado?"): Descoberta › Redes dos agentes.

const (
	// watchNetKeep: a rede em que nenhum agente fala há mais tempo que isso sai da lista. Mudou de endereço, ou acabou.
	watchNetKeep = 30 * 24 * time.Hour
	// watchSuggest: quantos agentes a tela aponta para atualizar.
	watchSuggest = 3
)

type watchAgent struct{ ID, Name, Seen string }

type watchNetRow struct {
	Prefix, Place string       // Place: o prédio da maioria dos agentes dela
	Agents, On    int          // com o agente; destes, os que estão falando
	Seen          int          // endereços sem o agente, que poderiam ter
	Watchers      []watchAgent // os de agora
	Why, Do       string       // sem vigia: por quê, e o que fazer
	Suggest       []watchAgent // por onde começar
}

type watchView struct {
	Minutes int // 0: o vigia está desligado
	Without []watchNetRow
	With    []watchNetRow
	Waiting []watchNetRow // têm quem vigie, e o servidor ainda não escolheu: ele acabou de subir
	Wait    int           // minutos, no máximo, até escolher
	Single  int           // das que têm, as que têm um só
}

// net24: a /24 de um endereço, que é o que um vigia alcança.
func net24(ip netip.Addr) string { return netip.PrefixFrom(ip, 24).Masked().String() }

// watching: os vigias de agora, por rede.
func (a *api) watching() map[string]map[string]time.Time {
	now, gap := a.now(), a.watchGap()
	out := map[string]map[string]time.Time{}
	a.netWatch.mu.Lock()
	defer a.netWatch.mu.Unlock()
	for key, who := range a.netWatch.nets {
		for id, x := range who {
			if now.Sub(x.at) > gap {
				continue
			}
			if out[key] == nil {
				out[key] = map[string]time.Time{}
			}
			out[key][id] = x.at
		}
	}
	return out
}

// watchNets junta as redes em que há agente e as em que só se viu computador sem ele. nil: os vizinhos estão desligados.
func (a *api) watchNets(ctx context.Context, hosts []hostRow, nb *neighborsView) (*watchView, error) {
	if !a.neighborsOn() {
		return nil, nil
	}
	v := &watchView{Minutes: a.watchMinutes(), Wait: cmp.Or(a.checkinMinutes(), 60)}
	if v.Minutes == 0 {
		return v, nil
	}
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	able, err := a.store.MachinesWithCapability(ctx, protocol.CapabilityNeighborPing)
	if err != nil {
		return nil, fmt.Errorf("agentes que vigiam: %w", err)
	}
	away, err := a.store.MachinesOnRelay(ctx)
	if err != nil {
		return nil, fmt.Errorf("agentes fora da rede: %w", err)
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return nil, err
	}
	type member struct {
		id       string
		seen     time.Time
		on, able bool
	}
	type group struct {
		members []member
		places  map[string]int
		ips     map[string]bool
	}
	groups := map[string]*group{}
	of := func(key string) *group {
		g := groups[key]
		if g == nil {
			g = &group{places: map[string]int{}, ips: map[string]bool{}}
			groups[key] = g
		}
		return g
	}
	now := a.now()
	for _, r := range rows {
		if _, out := slices.BinarySearch(away, r.ID); out { // a rede da casa de alguém não é da instituição
			continue
		}
		p, err := netip.ParsePrefix(watchNet(r.State, r.CheckinAddr))
		if err != nil || now.Sub(r.LastSeenAt) > watchNetKeep {
			continue
		}
		g := of(net24(p.Addr()))
		_, ok := slices.BinarySearch(able, r.ID)
		g.members = append(g.members, member{id: r.ID, seen: r.LastSeenAt, on: now.Sub(r.LastSeenAt) <= a.watchGap(), able: ok})
		if b := where[r.ID].Asset.Building; b != "" {
			g.places[texto.PlaceName(b)]++
		}
	}
	lone := func(ipText string, d deviceInfo) {
		if ip, err := netip.ParseAddr(ipText); err == nil && ip.Is4() && d.Installable {
			of(net24(ip)).ips[ipText] = true
		}
	}
	for _, h := range hosts {
		lone(h.IP, h.deviceInfo)
	}
	if nb != nil {
		for _, s := range nb.Subnets {
			for _, n := range s.Rows {
				lone(n.IP, n.deviceInfo)
			}
		}
	}

	nameOf := func(id string) string { return cmp.Or(where[id].Name, short(id)) }
	watching := a.watching()
	for key, g := range groups {
		row := watchNetRow{Prefix: key, Agents: len(g.members), Seen: len(g.ips)}
		for p, n := range g.places {
			if row.Place == "" || n > g.places[row.Place] || n == g.places[row.Place] && p < row.Place {
				row.Place = p
			}
		}
		// O que falou por último vem antes: é o mais provável de estar lá.
		slices.SortFunc(g.members, func(x, y member) int { return cmp.Or(y.seen.Compare(x.seen), strings.Compare(x.id, y.id)) })
		ready := 0
		for _, m := range g.members {
			if m.on {
				row.On++
				if m.able {
					ready++
				}
			}
			if at, ok := watching[key][m.id]; ok {
				row.Watchers = append(row.Watchers, watchAgent{ID: m.id, Name: nameOf(m.id), Seen: a.stamp(at)})
			}
		}
		if len(row.Watchers) > 0 {
			if len(row.Watchers) == 1 {
				v.Single++
			}
			v.With = append(v.With, row)
			continue
		}
		if ready > 0 {
			v.Waiting = append(v.Waiting, row)
			continue
		}
		suggest := func(pick func(member) bool) {
			for _, m := range g.members {
				if pick(m) && len(row.Suggest) < watchSuggest {
					row.Suggest = append(row.Suggest, watchAgent{ID: m.id, Name: nameOf(m.id), Seen: a.stamp(m.seen)})
				}
			}
		}
		switch {
		case len(g.members) == 0:
			row.Why = "Nenhum computador com o agente."
			row.Do = "Instale o agente em um computador dela que costume ficar ligado. Com dois, um cobre o outro."
		case row.On > 0:
			row.Why = "Os agentes ligados são de uma versão que não vigia."
			row.Do = "Atualize o agente de um destes:"
			suggest(func(m member) bool { return m.on })
		default:
			row.Why = "Nenhum computador com o agente está ligado."
			row.Do = "Ligue um destes, ou instale o agente em um que fique ligado:"
			suggest(func(member) bool { return true })
		}
		v.Without = append(v.Without, row)
	}
	byNet := func(x, y watchNetRow) int {
		return netip.MustParsePrefix(x.Prefix).Addr().Compare(netip.MustParsePrefix(y.Prefix).Addr())
	}
	slices.SortFunc(v.With, byNet)
	slices.SortFunc(v.Waiting, byNet)
	// Primeiro as redes em que há mais computador sem ninguém olhando.
	slices.SortFunc(v.Without, func(x, y watchNetRow) int {
		return cmp.Or(cmp.Compare(y.Seen+y.Agents, x.Seen+x.Agents), byNet(x, y))
	})
	return v, nil
}

var _ = template.Must(pages.New("vigias").Parse(`{{define "vigia-rede"}}<td><strong><code>{{.Prefix}}</code></strong>{{if .Place}}<span class="descoberta-linha">{{.Place}}</span>{{end}}</td>
<td>{{.Agents}} com o agente{{if .Agents}}, {{.On}} ligado(s){{end}}{{if .Seen}}<small class="descoberta-linha"><a href="/painel/descoberta?rede={{.Prefix}}&amp;tipo=computadores#resultados">{{.Seen}} sem o agente</a></small>{{end}}</td>{{end}}
{{with .}}<div class="card" id="vigias"><div class="card-cab"><h2>Vigias da rede</h2><span class="muted">{{if .Minutes}}{{len .Without}} rede(s) sem vigia · {{len .With}} com vigia{{if .Waiting}} · {{len .Waiting}} esperando{{end}}{{else}}desligado{{end}}</span></div>
{{if not .Minutes}}<p class="muted">O vigia está desligado: ninguém avisa quando um computador sem o agente liga. Liga em <a href="/painel/configuracao?aba=parametros">Configuração › Parâmetros</a> (Vigia da rede).</p>{{else}}
<p class="muted">Em cada rede, o servidor escolhe até dois agentes para ver quem está ligado, a cada {{.Minutes}} minutos. Na rede sem vigia, um computador sem o agente liga e ninguém avisa.</p>
{{if .Without}}<h3>Sem vigia</h3><div class="tabela"><table><thead><tr><th>Rede</th><th>Computadores</th><th>Por quê</th><th>O que fazer</th></tr></thead><tbody>
{{range .Without}}<tr>{{template "vigia-rede" .}}<td>{{.Why}}</td><td>{{.Do}}{{if .Suggest}}<ul class="vigia-sugestoes">{{range .Suggest}}<li><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a> <small class="muted">falou em {{.Seen}}</small></li>{{end}}</ul>{{end}}</td></tr>{{end}}</tbody></table></div>
{{else if .Waiting}}{{else if .With}}<p class="aviso ok">Todas as redes conhecidas têm vigia.</p>{{else}}<p class="vazio">Nenhuma rede conhecida ainda. Elas aparecem quando os agentes contam o endereço deles.</p>{{end}}
{{if .Waiting}}<details class="descoberta-ajuda"><summary>{{len .Waiting}} rede(s) esperando o servidor escolher</summary><p class="muted">Nada a fazer: ele escolhe no próximo contato dos agentes, em até {{.Wait}} minutos. Acontece quando o servidor reinicia.</p><div class="tabela"><table><thead><tr><th>Rede</th><th>Computadores</th></tr></thead><tbody>{{range .Waiting}}<tr>{{template "vigia-rede" .}}</tr>{{end}}</tbody></table></div></details>{{end}}
{{if .With}}<details class="descoberta-ajuda"><summary>Ver as {{len .With}} redes com vigia{{if .Single}} ({{.Single}} com um só){{end}}</summary><div class="tabela"><table><thead><tr><th>Rede</th><th>Computadores</th><th>Vigias</th></tr></thead><tbody>
{{range .With}}<tr>{{template "vigia-rede" .}}<td>{{range .Watchers}}<span class="descoberta-linha"><a href="/painel/maquinas/{{.ID}}">{{.Name}}</a> <small class="muted">falou em {{.Seen}}</small></span>{{end}}{{if eq (len .Watchers) 1}}<span class="tipo-conf baixa">um só</span>{{end}}</td></tr>{{end}}</tbody></table></div></details>{{end}}
<p class="muted">Entram as redes em que algum agente falou nos últimos 30 dias e as em que se viu computador sem o agente, divididas de 254 em 254 endereços, que é o que um vigia alcança. Quem fala pelo relé fica de fora.</p>{{end}}</div>{{end}}`))
