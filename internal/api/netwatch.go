package api

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"net/http"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/alerts"
	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/devclass"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/telegram"
)

// O vigia da rede (docs/vizinhos.md, "Está ligado?"): em cada rede, dois agentes pingam os endereços em volta. O servidor
// escolhe quem vigia, cruza quem está ligado com o inventário e avisa quando falta o agente.

// NeighborWatchKey: de quantos em quantos minutos; "0" desliga.
const NeighborWatchKey = "PATCHD_VIZINHOS_VIGIA"

const (
	// watchersPerNet: dois, para a rede não ficar sem vigia quando um é desligado.
	watchersPerNet = 2
	// arrivalRecent: a resposta mais velha que isso não diz que ele está ligado agora.
	arrivalRecent = 20 * time.Minute
	// arrivalDay: o dia dos avisos vira às 8h UTC, a madrugada no Brasil: quem liga de manhã avisa uma vez no dia.
	arrivalDay = 8 * time.Hour
	// arrivalCheck: o mínimo entre duas conferências. De manhã, todos os vigias falam quase ao mesmo tempo.
	arrivalCheck = 30 * time.Second
)

// netWatcher: um agente no papel de vigia.
type netWatcher struct {
	at  time.Time // quando falou por último
	net string    // a rede, como está na placa dele
}

type netWatch struct {
	mu   sync.Mutex
	nets map[string]map[string]netWatcher // a /24 → quem a vigia
	up   map[string][]protocol.Neighbor   // de cada agente, os vizinhos que responderam ligados
	rung map[string]time.Time             // os que já tocaram a campainha
	wake chan struct{}                    // chegou gente nova
}

// WithArrivals entrega aos avisos quem está ligado e sem o agente.
func WithArrivals(s *alerts.ArrivalSource) Option {
	return func(a *api) { s.Set(a.arrivals) }
}

// watchMinutes: o passo do vigia; 0: desligado.
func (a *api) watchMinutes() int {
	if !a.neighborsOn() {
		return 0
	}
	n, err := strconv.Atoi(a.params.Value(NeighborWatchKey))
	if err != nil || n < protocol.MinWatchMinutes || n > protocol.MaxWatchMinutes {
		return 0
	}
	return n
}

// watchGap: quanto um agente em dia pode ficar sem falar.
func (a *api) watchGap() time.Duration {
	return time.Duration(cmp.Or(a.checkinMinutes(), 60)+15) * time.Minute
}

// virtualMAC: as placas que um programa de máquina virtual põe no computador. A rede delas é só dele.
func virtualMAC(mac string) bool {
	return slices.ContainsFunc([]string{"00:15:5d", "00:50:56", "0a:00:27", "02:42"}, func(p string) bool { return strings.HasPrefix(mac, p) })
}

// watchNet escolhe a rede que o agente vigia: a da placa por onde ele fala com o servidor. Com um encaminhador no meio, que
// esconde o endereço, a primeira placa de verdade. Vazio: nenhuma serve.
func watchNet(st *protocol.MachineState, addr string) string {
	if st == nil {
		return ""
	}
	best, rank := "", 0
	for _, n := range st.Interfaces {
		if !n.Up {
			continue
		}
		for _, s := range n.IPv4 {
			p, err := netip.ParsePrefix(s)
			if err != nil || !p.Addr().Is4() || p.Addr().IsLinkLocalUnicast() || p.Addr().IsLoopback() || p.Bits() < 8 || p.Bits() > 29 {
				continue
			}
			r := 0
			switch {
			case p.Addr().String() == addr:
				r = 3
			case n.MAC != "" && !n.LocalMAC && !virtualMAC(n.MAC):
				r = 2
			case n.MAC != "" && !n.LocalMAC:
				r = 1 // dentro de uma máquina virtual, esta é a placa dela
			}
			if r > rank {
				best, rank = p.String(), r
			}
		}
	}
	return best
}

// watchOrder: este agente vigia a rede dele? nil: não.
func (a *api) watchOrder(r *http.Request, id string, caps []string, st *protocol.MachineState) *protocol.NeighborWatchOrder {
	minutes := a.watchMinutes()
	net := watchNet(st, remoteIP(r))
	w, now := &a.netWatch, a.now()
	w.mu.Lock()
	defer w.mu.Unlock()
	if st == nil { // não contou nada das placas: fica como estava
		for _, who := range w.nets {
			net = cmp.Or(net, who[id].net)
		}
	}
	if minutes == 0 || net == "" || viaRelay(r.Context()) || !slices.Contains(caps, protocol.CapabilityNeighborPing) {
		w.leave(id, "")
		return nil
	}
	p := netip.MustParsePrefix(net)
	key := netip.PrefixFrom(p.Addr(), 24).Masked().String()
	w.leave(id, key)
	who := w.nets[key]
	maps.DeleteFunc(who, func(_ string, x netWatcher) bool { return now.Sub(x.at) > a.watchGap() })
	if _, mine := who[id]; !mine && len(who) >= watchersPerNet {
		return nil
	}
	if who == nil {
		if w.nets == nil {
			w.nets = map[string]map[string]netWatcher{}
		}
		who = map[string]netWatcher{}
		w.nets[key] = who
	}
	who[id] = netWatcher{at: now, net: net}
	return &protocol.NeighborWatchOrder{Minutes: minutes, Net: net}
}

// leave tira o agente das redes que ele não vigia mais. Com w.mu.
func (w *netWatch) leave(id, keep string) {
	for k, who := range w.nets {
		if k != keep {
			delete(who, id)
		}
		if len(who) == 0 {
			delete(w.nets, k)
		}
	}
}

// noteUp guarda quem o agente viu ligado, e adianta a conferência.
func (a *api) noteUp(id string, st *protocol.MachineState) {
	if st == nil {
		return
	}
	var up []protocol.Neighbor
	for _, n := range st.Neighbors {
		if n.Ping.On() && a.now().Sub(n.Ping.At) < a.watchGap() {
			up = append(up, n)
		}
	}
	w := &a.netWatch
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(up) == 0 {
		delete(w.up, id)
		return
	}
	if w.up == nil {
		w.up = map[string][]protocol.Neighbor{}
	}
	w.up[id] = up
	if w.wake != nil {
		select {
		case w.wake <- struct{}{}:
		default:
		}
	}
}

// arrival: um computador ligado e sem o agente.
type arrival struct {
	n      protocol.Neighbor
	dev    deviceInfo
	name   string
	by     string // quem viu
	unsure bool   // só o TTL 64 diz algo dele: pode ser uma TV
}

// key: a chave do aviso. Um por dia; o que talvez nem seja computador, um só (os avisos guardam as chaves por 90 dias).
func (x arrival) key(now time.Time) string {
	k := "ligou:" + labelKey(x.n.MAC, x.n.IP)
	if x.unsure {
		return k
	}
	return k + ":" + now.UTC().Add(-arrivalDay).Format(time.DateOnly)
}

// pingSystem: quem responde com este TTL.
func pingSystem(ttl int) string {
	switch {
	case ttl >= protocol.TTLCard:
		return fmt.Sprintf("só a placa de rede (TTL %d)", ttl)
	case ttl > protocol.TTLWindows:
		return fmt.Sprintf("Windows (TTL %d)", ttl)
	case ttl > protocol.TTLUnix:
		return fmt.Sprintf("Linux ou Mac (TTL %d)", ttl)
	case ttl > 0:
		return fmt.Sprintf("sistema desconhecido (TTL %d)", ttl)
	}
	return "não responde ao ping"
}

// system: o que ele é, para quem vai instalar.
func (x arrival) system() string {
	s := pingSystem(x.n.Ping.TTL)
	switch {
	case x.unsure:
		return "pode ser Linux, Mac ou outro aparelho (TTL " + strconv.Itoa(x.n.Ping.TTL) + ")"
	case x.n.Ping.TTL == 0 || x.dev.Manual || x.dev.Kind == devclass.Mac || x.dev.Kind == devclass.Linux || x.dev.Kind == devclass.Apple:
		if s = x.dev.KindLabel; x.n.Ping.TTL > 0 {
			s += fmt.Sprintf(" (TTL %d)", x.n.Ping.TTL)
		}
	}
	return s
}

// netUp: quem respondeu ligado há menos de age, é computador, e não tem o agente nem foi dispensado dele.
func (a *api) netUp(ctx context.Context, age time.Duration) ([]arrival, error) {
	now := a.now()
	best := map[string]arrival{}
	a.netWatch.mu.Lock()
	for id, list := range a.netWatch.up {
		for _, n := range list {
			if d := now.Sub(n.Ping.At); d > age || d < -age {
				continue
			}
			k := labelKey(n.MAC, n.IP)
			old, ok := best[k]
			switch {
			case !ok || n.Ping.At.After(old.n.Ping.At):
				if ok && n.Ping.UpAt == nil { // o outro viu ligar
					p := *n.Ping
					p.UpAt, n.Ping = old.n.Ping.UpAt, &p
				}
				best[k] = arrival{n: n, by: id}
			case old.n.Ping.UpAt == nil && n.Ping.UpAt != nil:
				p := *old.n.Ping
				p.UpAt, old.n.Ping = n.Ping.UpAt, &p
				best[k] = old
			}
		}
	}
	a.netWatch.mu.Unlock()
	if len(best) == 0 {
		return nil, nil
	}
	rows, err := a.inventoryList(ctx)
	if err != nil {
		return nil, err
	}
	trend, err := a.trendSightings(ctx)
	if err != nil {
		return nil, err
	}
	fleet := coverage.NewFleet(coverageMachines(rows), trend)
	labels, err := a.store.DeviceLabels(ctx)
	if err != nil {
		return nil, fmt.Errorf("etiquetas da rede: %w", err)
	}
	exempt, err := a.store.CoverageExemptions(ctx)
	if err != nil {
		return nil, fmt.Errorf("dispensados do agente: %w", err)
	}
	names := make([]string, len(exempt))
	for i, e := range exempt {
		names[i] = e.Name
	}
	var out []arrival
	for _, x := range best {
		x.dev = classify(neighborInput(x.n), x.n.IP, labels)
		if !x.dev.Installable {
			continue
		}
		s := neighborSighting(x.n, x.dev)
		if _, ok := fleet.Owner(s); ok || coverage.ExemptBy(names, s.Name) != "" {
			continue
		}
		x.name, x.unsure = s.Name, x.dev.Kind == devclass.Unknown
		out = append(out, x)
	}
	// Os certos antes dos duvidosos, e o que acabou de ligar em cima.
	slices.SortFunc(out, func(x, y arrival) int {
		if x.unsure != y.unsure {
			return map[bool]int{true: 1, false: -1}[x.unsure]
		}
		return cmp.Or(y.since().Compare(x.since()), strings.Compare(x.n.IP, y.n.IP))
	})
	return out, nil
}

// since: quando ligou, se alguém viu; senão, quando respondeu.
func (x arrival) since() time.Time {
	if x.n.Ping.UpAt != nil {
		return *x.n.Ping.UpAt
	}
	return x.n.Ping.At
}

// arrivals: para os canais de aviso (internal/alerts).
func (a *api) arrivals(ctx context.Context) ([]alerts.Arrival, error) {
	if a.watchMinutes() == 0 {
		return nil, nil
	}
	list, err := a.netUp(ctx, arrivalRecent)
	if err != nil || len(list) == 0 {
		return nil, err
	}
	where, err := a.equipByID(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]alerts.Arrival, 0, len(list))
	for _, x := range list {
		out = append(out, alerts.Arrival{Key: x.key(a.now()), Name: x.name, IP: x.n.IP, System: x.system(), Near: nearText(where[x.by], x.by),
			At: x.since(), Up: x.n.Ping.UpAt != nil})
	}
	return out, nil
}

// nearText: o computador que o viu, e onde fica: é por ali que se procura.
func nearText(e equip, id string) string {
	s := cmp.Or(e.Name, short(id))
	if p := placeOf(e); p != "" {
		s += " (" + p + ")"
	}
	return s
}

// netWatchLoop: quando um vigia conta que há gente ligada, confere na hora e toca a campainha dos avisos se falta o agente em
// alguém.
func (a *api) netWatchLoop(ctx context.Context) {
	if reports, err := a.store.NeighborReports(ctx); err != nil {
		a.logger.Warn("vigia da rede: ler os vizinhos guardados", "error", err)
	} else {
		for id, list := range reports {
			a.noteUp(id, &protocol.MachineState{Neighbors: list})
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case <-a.netWatch.wake:
		}
		if err := a.ringArrivals(ctx); err != nil && ctx.Err() == nil {
			a.logger.Error("vigia da rede", "error", err)
		}
		t := time.NewTimer(arrivalCheck)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		}
	}
}

// ringArrivals toca a campainha uma vez por chave.
func (a *api) ringArrivals(ctx context.Context) error {
	if a.ring == nil || a.watchMinutes() == 0 {
		return nil
	}
	list, err := a.netUp(ctx, arrivalRecent)
	if err != nil {
		return err
	}
	now, fresh := a.now(), false
	w := &a.netWatch
	w.mu.Lock()
	if w.rung == nil {
		w.rung = map[string]time.Time{}
	}
	maps.DeleteFunc(w.rung, func(_ string, at time.Time) bool { return now.Sub(at) > 48*time.Hour })
	for _, x := range list {
		k := x.key(now)
		if _, ok := w.rung[k]; !ok {
			fresh = true
		}
		w.rung[k] = now
	}
	w.mu.Unlock()
	if fresh {
		a.ring()
	}
	return nil
}

// tgOnRows: quantos o /ligados mostra.
const tgOnRows = 15

// tgOnCommand: o /ligados, os computadores sem o agente que estão ligados.
func (a *api) tgOnCommand(ctx context.Context, c *telegram.Client, chat int64) {
	if a.watchMinutes() == 0 {
		a.tgSend(ctx, c, chat, tgWarn("O vigia da rede está desligado. Ligue em Configuração › Parâmetros › Agentes: Vizinhos na rede e Vigia da rede."), nil)
		return
	}
	list, err := a.netUp(ctx, a.watchGap())
	where := map[string]equip{}
	if err == nil && len(list) > 0 {
		where, err = a.equipByID(ctx)
	}
	if err != nil {
		a.logger.Error("Telegram: os ligados sem o agente", "error", err)
		a.tgSend(ctx, c, chat, tgWarn("Não deu para montar a lista agora; tente de novo em instantes."), nil)
		return
	}
	if len(list) == 0 {
		a.tgSend(ctx, c, chat, "✅ Nenhum computador ligado sem o agente, nas redes com vigia.", nil)
		return
	}
	h := telegram.Fmt("🟢 <b>Ligados sem o agente: %d</b>", len(list))
	for _, x := range list[:min(len(list), tgOnRows)] {
		when := "respondeu em " + a.stamp(x.n.Ping.At)
		if x.n.Ping.UpAt != nil {
			when = "ligou em " + a.stamp(*x.n.Ping.UpAt)
		}
		h += telegram.Fmt("\n\n💻 <b>%s</b> · ", cmp.Or(x.name, "Sem nome")) + telegram.Code(x.n.IP) + telegram.Fmt("\n%s · %s\n📍 perto de %s", x.system(), when, nearText(where[x.by], x.by))
	}
	if n := len(list) - tgOnRows; n > 0 {
		h += telegram.Fmt("\n\ne mais %d, na Descoberta de rede", n)
	}
	a.tgSend(ctx, c, chat, h, nil)
}

// --- Na tela -------------------------------------------------------------------------------

// As situações de um endereço, no filtro e no CSV.
const (
	powerOn   = "ligado" // há um sistema respondendo
	powerCard = "placa"  // só a placa de rede responde
	powerWas  = "antes"  // respondeu, e faz tempo
)

// powerInfo: está ligado? Power vazio: não se sabe.
type powerInfo struct {
	Power, PowerLabel string
	PowerAt           time.Time
	TTL               int
}

func (a *api) powerOf(p *protocol.NeighborPing, dev deviceInfo) powerInfo {
	if p == nil {
		return powerInfo{}
	}
	v := powerInfo{PowerAt: p.At, TTL: p.TTL}
	switch old := a.now().Sub(p.At) > a.watchGap()+arrivalRecent; {
	case old && !p.On():
		v.Power, v.PowerLabel = powerWas, "Só a placa de rede respondia em "+a.stamp(p.At)
	case old:
		v.Power, v.PowerLabel = powerWas, "Visto ligado em "+a.stamp(p.At)
	case !dev.Installable: // a impressora e o switch também respondem com 255
		v.Power, v.PowerLabel = powerOn, "Ligado"
	case p.On():
		v.Power, v.PowerLabel = powerOn, "Ligado · "+pingSystem(p.TTL)
		if p.UpAt != nil {
			v.PowerLabel += " · desde " + a.stamp(*p.UpAt)
		}
	case isComputer(dev.Kind) || dev.Kind == devclass.Apple || p.OnTTL > 0:
		v.Power, v.PowerLabel = powerCard, fmt.Sprintf("Desligado: só a placa de rede responde (TTL %d)", p.TTL)
	default:
		v.Power, v.PowerLabel = powerCard, fmt.Sprintf("Só a placa de rede responde (TTL %d): computador desligado ou equipamento de rede", p.TTL)
	}
	return v
}

// newerPing: dos relatos do mesmo aparelho, a resposta mais nova.
func newerPing(a, b protocol.Neighbor) *protocol.NeighborPing {
	switch {
	case b.Ping == nil || a.MAC != "" && b.MAC != "" && a.MAC != b.MAC:
		return a.Ping
	case a.Ping == nil || b.Ping.At.After(a.Ping.At):
		return b.Ping
	}
	return a.Ping
}
