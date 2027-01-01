package vizinhos

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/safego"
)

// Os prazos.
const (
	// RefreshEvery: com o parâmetro ligado, a tabela ARP é lida e sondada de tanto em tanto.
	RefreshEvery = 6 * time.Hour
	// probeAgain: a sondagem de um vizinho vale por esse tempo (as portas mudam pouco).
	probeAgain = 24 * time.Hour
	// forgetAfter: o vizinho que some da tabela ARP e da varredura sai da lista depois disso.
	forgetAfter = 7 * 24 * time.Hour
	// MaxSweep: os endereços de uma varredura (a /24 em volta da máquina, no máximo quatro).
	MaxSweep      = 1024
	dialTimeout   = 400 * time.Millisecond
	lookupTimeout = time.Second
)

// Net: uma rede da máquina (o endereço dela e o prefixo).
type Net struct {
	Self   netip.Addr
	Prefix netip.Prefix
}

// Watcher guarda os vizinhos e os atualiza em segundo plano (com o parâmetro ligado).
type Watcher struct {
	// Os de fora (os testes trocam).
	Nets   func() []Net
	ARP    func(context.Context) ([]Entry, error)
	Dial   func(ctx context.Context, ip netip.Addr, port int) bool
	Lookup func(ctx context.Context, ip netip.Addr) string
	Now    func() time.Time
	// O detalhe (detail.go), só com o servidor pedindo: o que o equipamento diz de si.
	Banner  func(ctx context.Context, ip netip.Addr, port int) map[string]string
	NetBIOS func(ctx context.Context, ip netip.Addr) string
	MDNS    func(ctx context.Context) map[netip.Addr]MDNSInfo
	// Ping pergunta a cada endereço se está ligado e devolve o TTL de quem respondeu (watch.go). nil: não sabe.
	Ping func(ctx context.Context, ips []netip.Addr) (map[netip.Addr]int, error)
	// OnUp: o vigia viu alguém ligar. O agente manda a lista logo, porque o computador pode ser desligado em seguida.
	OnUp func()
	// Away: a máquina está fora da rede (fala com o servidor pelo relé: em casa, num hotel).
	// Então o que está em volta não é da instituição: não coleta, não varre, não manda, e
	// esquece o que leu (nil: sempre na rede).
	Away func() bool

	mu      sync.Mutex
	on      bool
	detail  bool // o servidor entende o detalhe (CheckinResponse.NeighborDetail)
	ttl     bool // o servidor entende o Ping (CheckinResponse.NeighborTTL)
	started bool
	kick    chan struct{}
	list    map[netip.Addr]*known
	watch   watchState
}

type known struct {
	n        protocol.Neighbor
	probedAt time.Time
	detailed bool // a sondagem foi a detalhada
	up       bool // havia um sistema ligado na última volta
	misses   int  // as voltas seguidas do vigia sem resposta
	again    bool // ligou agora: as portas são lidas de novo
}

// cardOnly: só a placa responde. Sondar as portas agora não diz nada, e apagaria o que se sabe do sistema.
func (k *known) cardOnly() bool { return k.n.Ping != nil && !k.n.Ping.On() }

// New cria o vigia com a rede, a tabela ARP e a sondagem de verdade.
func New() *Watcher {
	return &Watcher{Nets: systemNets, ARP: readARP, Dial: dialTCP, Lookup: lookupName, Now: time.Now,
		Banner: grabBanners, NetBIOS: netbiosName, MDNS: queryMDNS, Ping: pingAll}
}

func (w *Watcher) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// SetEnabled liga ou desliga (o check-in diz). Ligado pela primeira vez, a atualização em
// segundo plano começa (até ctx acabar); desligado, a lista some do estado.
func (w *Watcher) SetEnabled(ctx context.Context, on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	was := w.on
	w.on = on
	switch {
	case on && !w.started:
		w.started, w.kick = true, make(chan struct{}, 1)
		safego.Loop(ctx, nil, "vizinhos da rede", w.loop)
	case on && !was:
		// Religado: atualiza já, e não só no próximo tique (que pode estar a 6 h).
		select {
		case w.kick <- struct{}{}:
		default:
		}
	}
}

func (w *Watcher) loop(ctx context.Context) {
	for {
		w.mu.Lock()
		on := w.on
		w.mu.Unlock()
		if on {
			w.Refresh(ctx)
		}
		t := time.NewTimer(RefreshEvery)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-w.kick:
			t.Stop()
		}
	}
}

func (w *Watcher) away() bool { return w.Away != nil && w.Away() }

// Report: os vizinhos para o estado (nil: desligado, fora da rede ou nenhum).
func (w *Watcher) Report() []protocol.Neighbor {
	away := w.away()
	w.mu.Lock()
	defer w.mu.Unlock()
	if away {
		w.list = nil               // o que foi lido fora da rede (antes de a rota mudar) não fica para depois
		w.watch.last = time.Time{} // de volta, ninguém "ligou agora" só porque o vigia chegou
		return nil
	}
	if !w.on || len(w.list) == 0 {
		return nil
	}
	now := w.now()
	out := make([]protocol.Neighbor, 0, len(w.list))
	for ip, k := range w.list {
		if now.Sub(k.n.SeenAt) > forgetAfter {
			delete(w.list, ip)
			continue
		}
		n := k.n
		if !w.detail {
			// O servidor anterior não entende o detalhe nem as portas novas (descartaria o
			// vizinho inteiro): vai como antes.
			n.Detail, n.Ports = nil, basePorts(n.Ports)
		}
		if !w.ttl {
			if n.Ping = nil; n.Source == protocol.NeighborWatch {
				n.Source = protocol.NeighborARP
			}
		}
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b protocol.Neighbor) int {
		x, _ := netip.ParseAddr(a.IP)
		y, _ := netip.ParseAddr(b.IP)
		return x.Compare(y)
	})
	if len(out) > protocol.MaxNeighbors {
		out = out[:protocol.MaxNeighbors]
	}
	return out
}

// mine: as redes IPv4 da máquina e os endereços dela (que não são vizinhos).
func (w *Watcher) mine() ([]Net, map[netip.Addr]bool) {
	nets := w.Nets()
	self := map[netip.Addr]bool{}
	for _, n := range nets {
		self[n.Self] = true
	}
	return nets, self
}

// inNets: o endereço é de uma máquina numa das redes (não a rede nem o broadcast).
func inNets(ip netip.Addr, nets []Net) bool {
	for _, n := range nets {
		if n.Prefix.Contains(ip) && ip != n.Prefix.Masked().Addr() && ip != broadcast(n.Prefix) {
			return true
		}
	}
	return false
}

func broadcast(p netip.Prefix) netip.Addr {
	a := p.Masked().Addr().As4()
	host := uint32(1)<<(32-p.Bits()) - 1
	v := uint32(a[0])<<24 | uint32(a[1])<<16 | uint32(a[2])<<8 | uint32(a[3])
	v |= host
	return netip.AddrFrom4([4]byte{byte(v >> 24), byte(v >> 16), byte(v >> 8), byte(v)}) // #nosec G115 -- bytes de um IPv4
}

// Refresh lê a tabela ARP e sonda os vizinhos da rede da máquina que ainda não foram sondados
// (ou cuja sondagem passou de um dia).
func (w *Watcher) Refresh(ctx context.Context) {
	if w.away() {
		return
	}
	entries, err := w.ARP(ctx)
	if err != nil {
		return
	}
	w.observe(ctx, entries, protocol.NeighborARP, nil)
}

// take acha o vizinho na lista, ou o põe nela. Com outra placa no endereço, é outro aparelho: o que se sabia do anterior
// não vale para ele. Com w.mu.
func (w *Watcher) take(e Entry) *known {
	if w.list == nil {
		w.list = map[netip.Addr]*known{}
	}
	k := w.list[e.IP]
	if k == nil || e.MAC != "" && k.n.MAC != "" && e.MAC != k.n.MAC {
		k = &known{n: protocol.Neighbor{IP: e.IP.String()}}
		w.list[e.IP] = k
	}
	if e.MAC != "" { // quem só respondeu nas portas (sem MAC) não apaga o que a tabela ARP deu
		k.n.MAC = e.MAC
	}
	return k
}

// absorb põe na lista as entradas da tabela ARP que estão na rede da máquina, sondando as que
// precisam. ports, se não nil, traz as portas já sondadas (a varredura).
func (w *Watcher) absorb(ctx context.Context, entries []Entry, source string, ports map[netip.Addr][]int) {
	nets, self := w.mine()
	now := w.now()
	var todo []Entry
	w.mu.Lock()
	for _, e := range entries {
		if self[e.IP] || !inNets(e.IP, nets) {
			continue
		}
		k := w.take(e)
		k.n.SeenAt, k.n.Source = now.UTC().Truncate(time.Second), source
		if p, ok := ports[e.IP]; ok && !(w.detail && k.detailed) { // a sondagem detalhada já tem mais portas
			k.n.Ports, k.probedAt = p, now
		}
		// A varredura sonda só as portas de antes (para achar quem está ligado); o detalhe vem
		// aqui, só para quem respondeu, uma vez por dia.
		if k.cardOnly() && !k.probedAt.IsZero() {
			continue
		}
		if k.again || now.Sub(k.probedAt) > probeAgain || (w.detail && !k.detailed) {
			todo = append(todo, e)
		}
	}
	detail := w.detail
	w.mu.Unlock()
	results := w.probeAll(ctx, todo, detail)
	w.mu.Lock()
	for ip, r := range results {
		if k := w.list[ip]; k != nil {
			k.n.Ports, k.n.Name, k.n.Detail, k.probedAt, k.detailed = r.ports, r.name, r.detail, now, detail
			k.again = false
		}
	}
	w.mu.Unlock()
	if detail && len(results) > 0 {
		w.mergeMDNS(ctx)
	}
}

type probed struct {
	ports  []int
	name   string
	detail *protocol.NeighborDetail
}

// probeAll sonda as portas e o nome de cada um, 16 de cada vez.
func (w *Watcher) probeAll(ctx context.Context, list []Entry, detail bool) map[netip.Addr]probed {
	out := map[netip.Addr]probed{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, e := range list {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(ip netip.Addr) {
			defer wg.Done()
			defer func() { <-sem }()
			// O que um aparelho da rede responde não derruba o agente, que roda como SYSTEM.
			var r probed
			safego.Do(nil, "vizinho "+ip.String(), func() {
				r = probed{ports: w.ports(ctx, ip, detail), name: cleanName(w.Lookup(ctx, ip))}
				if detail {
					r.detail = w.describe(ctx, ip, r.ports)
				}
			})
			mu.Lock()
			out[ip] = r
			mu.Unlock()
		}(e.IP)
	}
	wg.Wait()
	return out
}

// ports sonda as portas (as de antes, ou com o detalhe as de NeighborDetailPorts), todas ao
// mesmo tempo: o tempo de um vizinho é o de uma tentativa, não a soma.
func (w *Watcher) ports(ctx context.Context, ip netip.Addr, detail bool) []int {
	list := protocol.NeighborPorts
	if detail {
		list = protocol.NeighborDetailPorts
	}
	ok := make([]bool, len(list))
	var wg sync.WaitGroup
	for i, p := range list {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok[i] = w.Dial(ctx, ip, p)
		}()
	}
	wg.Wait()
	var open []int
	for i, p := range list {
		if ok[i] {
			open = append(open, p)
		}
	}
	return open
}

// basePorts: só as portas de antes (para o servidor anterior).
func basePorts(ports []int) []int {
	var out []int
	for _, p := range ports {
		if slices.Contains(protocol.NeighborPorts, p) {
			out = append(out, p)
		}
	}
	return out
}

// cleanName: o nome do DNS reverso sem o ponto final, se for um nome de host válido.
func cleanName(s string) string {
	s = strings.TrimSuffix(strings.TrimSpace(s), ".")
	if (protocol.Neighbor{IP: "192.0.2.1", Name: s, Source: protocol.NeighborARP, SeenAt: time.Unix(1, 0)}).Check() != nil {
		return ""
	}
	return s
}

// sweepTargets: os endereços da varredura: em cada rede da máquina, a /24 em volta dela (ou
// a própria rede, se for menor), sem a rede, o broadcast e a própria máquina. No máximo
// MaxSweep.
func sweepTargets(nets []Net, self map[netip.Addr]bool) []netip.Addr {
	seen := map[netip.Addr]bool{}
	var out []netip.Addr
	for _, n := range nets {
		p := n.Prefix
		if p.Bits() < 24 {
			p = netip.PrefixFrom(n.Self, 24).Masked()
		}
		if p.Bits() > 30 {
			continue
		}
		for a := p.Masked().Addr().Next(); p.Contains(a) && a != broadcast(p); a = a.Next() {
			if self[a] || seen[a] || !inNets(a, nets) {
				continue
			}
			seen[a] = true
			out = append(out, a)
			if len(out) >= MaxSweep {
				return out
			}
		}
	}
	return out
}

// Sweep varre a rede da máquina (o job vizinhos): sonda as portas de cada endereço e, no fim,
// relê a tabela ARP. A tentativa de conexão faz a máquina perguntar o MAC de cada endereço,
// e toda estação ligada responde, mesmo com as portas fechadas: elas também entram.
func (w *Watcher) Sweep(ctx context.Context) (string, error) {
	if w.away() {
		return "", errors.New("a máquina está fora da rede (fala com o servidor pelo relé): a rede em volta dela não é da instituição, e a varredura não sai")
	}
	nets, self := w.mine()
	targets := sweepTargets(nets, self)
	if len(targets) == 0 {
		return "", fmt.Errorf("a máquina não tem rede IPv4 para varrer")
	}
	found := map[netip.Addr][]int{}     // os que responderam em alguma porta
	probedAll := map[netip.Addr][]int{} // todos os sondados (nil: nenhuma porta), para não sondar de novo
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 64)
	for _, ip := range targets {
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(ip netip.Addr) {
			defer wg.Done()
			defer func() { <-sem }()
			p := w.ports(ctx, ip, false) // a varredura acha quem está ligado; o detalhe vem depois, só para estes
			mu.Lock()
			probedAll[ip] = p
			if len(p) > 0 {
				found[ip] = p
			}
			mu.Unlock()
		}(ip)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	entries, _ := w.ARP(ctx)
	// Quem respondeu nas portas e não está na tabela ARP (outra rede pelo roteador, por
	// exemplo) entra sem MAC.
	have := map[netip.Addr]bool{}
	for _, e := range entries {
		have[e.IP] = true
	}
	for ip := range found {
		if !have[ip] {
			entries = append(entries, Entry{IP: ip})
		}
	}
	w.absorbSweep(ctx, entries, probedAll, found)
	live := 0
	for _, e := range entries {
		if !self[e.IP] && inNets(e.IP, nets) {
			live++
		}
	}
	return fmt.Sprintf("%d endereço(s) sondado(s) em %s; %d vizinho(s) ligado(s), %d com portas de computador abertas",
		len(targets), netsText(nets), live, len(found)), nil
}

// absorbSweep: como o absorb, mas aceita a entrada sem MAC (quem só respondeu nas portas), e
// não sonda de novo quem a varredura acabou de sondar (probed: todos os sondados).
func (w *Watcher) absorbSweep(ctx context.Context, entries []Entry, probed, ports map[netip.Addr][]int) {
	w.observe(ctx, entries, protocol.NeighborSweep, probed)
	// O nome de quem a varredura achou nas portas (o absorb só sonda quem nunca foi sondado).
	w.mu.Lock()
	var todo []netip.Addr
	for ip := range ports {
		if k := w.list[ip]; k != nil && k.n.Name == "" {
			todo = append(todo, ip)
		}
	}
	w.mu.Unlock()
	for _, ip := range todo {
		name := cleanName(w.Lookup(ctx, ip))
		w.mu.Lock()
		if k := w.list[ip]; k != nil {
			k.n.Name = name
		}
		w.mu.Unlock()
	}
}

func netsText(nets []Net) string {
	var s []string
	for _, n := range nets {
		s = append(s, n.Prefix.Masked().String())
	}
	return strings.Join(s, ", ")
}

// Kick pede uma atualização agora (a primeira depois de ligar, por exemplo).
func (w *Watcher) Kick() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.kick != nil {
		select {
		case w.kick <- struct{}{}:
		default:
		}
	}
}

// --- O sistema ---------------------------------------------------------------------------

// systemNets: as redes IPv4 das placas ligadas (sem loopback nem as de enlace local).
func systemNets() []Net {
	ifs, err := net.Interfaces()
	if err != nil {
		return nil
	}
	var out []Net
	for _, i := range ifs {
		if i.Flags&net.FlagUp == 0 || i.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := i.Addrs()
		for _, a := range addrs {
			ipn, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip, ok := netip.AddrFromSlice(ipn.IP)
			if !ok {
				continue
			}
			ip = ip.Unmap()
			ones, _ := ipn.Mask.Size()
			if !ip.Is4() || ip.IsLinkLocalUnicast() || ip.IsLoopback() || ones < 8 {
				continue
			}
			out = append(out, Net{Self: ip, Prefix: netip.PrefixFrom(ip, ones)})
		}
	}
	return out
}

func dialTCP(ctx context.Context, ip netip.Addr, port int) bool {
	d := net.Dialer{Timeout: dialTimeout}
	c, err := d.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), strconv.Itoa(port)))
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func lookupName(ctx context.Context, ip netip.Addr) string {
	ctx, cancel := context.WithTimeout(ctx, lookupTimeout)
	defer cancel()
	names, err := net.DefaultResolver.LookupAddr(ctx, ip.String())
	if err != nil || len(names) == 0 {
		return ""
	}
	return names[0]
}
