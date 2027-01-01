package vizinhos

import (
	"context"
	"net/netip"
	"slices"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/safego"
)

// O vigia da rede (docs/vizinhos.md, "Está ligado?"): de tempos em tempos, o agente que o servidor escolheu pinga os
// endereços em volta dele. O TTL da resposta separa o computador ligado do desligado em que só a placa responde, e diz o
// sistema. Quem aparece ligado vai ao servidor na hora.

// missesDown: as voltas sem resposta até dar por desligado. Uma só pode ser um pacote perdido.
const missesDown = 2

// miss: uma volta sem resposta.
func (k *known) miss() {
	if k.misses++; k.misses >= missesDown {
		k.up = false
	}
}

type watchState struct {
	order   protocol.NeighborWatchOrder
	on      bool
	started bool
	last    time.Time // a última volta. Zero, ou faz tempo (o computador dormiu): quem está ligado já estava
	kick    chan struct{}
}

// SetTTL diz se o servidor entende o Ping do vizinho (o check-in diz).
func (w *Watcher) SetTTL(on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.ttl = on
}

// SetWatch liga, muda ou desliga (nil) o vigia.
func (w *Watcher) SetWatch(ctx context.Context, o *protocol.NeighborWatchOrder) {
	w.mu.Lock()
	defer w.mu.Unlock()
	s := &w.watch
	if o == nil || w.Ping == nil || o.Minutes < protocol.MinWatchMinutes || o.Minutes > protocol.MaxWatchMinutes {
		s.on = false
		return
	}
	if s.on && s.order == *o {
		return
	}
	if !s.on || s.order.Net != o.Net {
		s.last = time.Time{}
	}
	s.on, s.order = true, *o
	if !s.started {
		s.started, s.kick = true, make(chan struct{}, 1)
		safego.Loop(ctx, nil, "vigia da rede", w.watchLoop)
		return
	}
	select {
	case s.kick <- struct{}{}:
	default:
	}
}

func (w *Watcher) watchLoop(ctx context.Context) {
	for {
		w.mu.Lock()
		on, every := w.watch.on, time.Duration(max(w.watch.order.Minutes, protocol.MinWatchMinutes))*time.Minute
		w.mu.Unlock()
		if on {
			w.Watch(ctx)
		}
		t := time.NewTimer(every)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-w.watch.kick:
			t.Stop()
		}
	}
}

// watchedNet: a rede que o servidor pediu, se ela é mesmo deste computador. Ele não manda o agente olhar outra.
func (w *Watcher) watchedNet() (Net, bool) {
	w.mu.Lock()
	want, on := w.watch.order.Net, w.watch.on && w.on
	w.mu.Unlock()
	if !on {
		return Net{}, false
	}
	for _, n := range w.Nets() {
		if n.Prefix.String() == want {
			return n, true
		}
	}
	return Net{}, false
}

// Watch dá uma volta: pinga a rede, lê a tabela ARP (o ping fez o computador perguntar o MAC de cada um) e avisa se alguém
// ligou.
func (w *Watcher) Watch(ctx context.Context) {
	n, ok := w.watchedNet()
	if !ok || w.away() {
		return
	}
	targets := sweepTargets([]Net{n}, map[netip.Addr]bool{n.Self: true})
	ttl, err := w.Ping(ctx, targets)
	if err != nil {
		return
	}
	// Quem estava ligado e não respondeu ganha outra chance antes de a volta contar.
	var quiet []netip.Addr
	w.mu.Lock()
	for _, ip := range targets {
		if k := w.list[ip]; k != nil && k.up && k.n.Ping != nil && k.n.Ping.TTL > 0 && ttl[ip] == 0 {
			quiet = append(quiet, ip)
		}
	}
	w.mu.Unlock()
	if more, err := w.Ping(ctx, quiet); err == nil {
		for ip, v := range more {
			ttl[ip] = v
		}
	}
	entries, _ := w.ARP(ctx)
	entries = slices.DeleteFunc(entries, func(e Entry) bool { return !slices.Contains(targets, e.IP) })
	for ip := range ttl {
		if !slices.ContainsFunc(entries, func(e Entry) bool { return e.IP == ip }) {
			entries = append(entries, Entry{IP: ip})
		}
	}
	if ctx.Err() != nil || w.away() {
		return
	}
	w.mu.Lock()
	every := time.Duration(w.watch.order.Minutes) * time.Minute
	first := w.watch.last.IsZero() || w.now().Sub(w.watch.last) > 3*every
	w.watch.last = w.now()
	w.mu.Unlock()
	ups := w.settle(ctx, entries, ttl, protocol.NeighborWatch, nil, !first)

	// Quem não apareceu de jeito nenhum.
	w.mu.Lock()
	for _, ip := range targets {
		k := w.list[ip]
		if k != nil && !slices.ContainsFunc(entries, func(e Entry) bool { return e.IP == ip }) { // os outros, o settle já contou
			k.miss()
		}
	}
	w.mu.Unlock()
	if (ups > 0 || first) && w.OnUp != nil {
		w.OnUp()
	}
}

// observe é o absorb, com o ping antes se o servidor entende: só de quem está na lista, que já conversou com este
// computador ou respondeu à varredura.
func (w *Watcher) observe(ctx context.Context, entries []Entry, source string, ports map[netip.Addr][]int) {
	w.mu.Lock()
	on := w.ttl && w.Ping != nil
	w.mu.Unlock()
	if !on {
		w.absorb(ctx, entries, source, ports)
		return
	}
	nets, self := w.mine()
	var ips []netip.Addr
	for _, e := range entries {
		if !self[e.IP] && inNets(e.IP, nets) && len(ips) < MaxSweep {
			ips = append(ips, e.IP)
		}
	}
	ttl, err := w.Ping(ctx, ips)
	if err != nil {
		w.absorb(ctx, entries, source, ports)
		return
	}
	w.settle(ctx, entries, ttl, source, ports, false)
}

// settle guarda quem respondeu, sonda quem falta e diz quantos ligaram. stamp: a hora em que alguém liga é conhecida, porque
// a volta anterior o viu desligado, ou não o viu.
func (w *Watcher) settle(ctx context.Context, entries []Entry, ttl map[netip.Addr]int, source string, ports map[netip.Addr][]int, stamp bool) (ups int) {
	start := w.now()
	now := start.UTC().Truncate(time.Second)
	nets, self := w.mine()
	entries = slices.DeleteFunc(slices.Clone(entries), func(e Entry) bool { return self[e.IP] || !inNets(e.IP, nets) })
	answered := func(k *known, v int) { // com w.mu
		p := protocol.NeighborPing{TTL: v, At: now}
		if old := k.n.Ping; old != nil {
			p.OnTTL, p.UpAt = old.OnTTL, old.UpAt
		}
		k.misses = 0
		if !p.On() {
			k.up, p.UpAt = false, nil
			k.n.Ping = &p
			return
		}
		if v > 0 {
			p.OnTTL = v
		}
		if !k.up {
			if k.up, p.UpAt = true, nil; stamp {
				p.UpAt = &now
			}
			ups++
		}
		k.n.Ping = &p
	}
	w.mu.Lock()
	for _, e := range entries {
		k := w.take(e)
		if v := ttl[e.IP]; v > 0 {
			was := k.up
			answered(k, v)
			k.again = k.again || k.up && !was && len(k.n.Ports) == 0
		}
	}
	w.mu.Unlock()
	w.absorb(ctx, entries, source, ports)

	// Quem está na rede e não responde ao ping (o firewall do Windows vem assim): ligado, se uma porta de computador abre.
	type door struct {
		ip   netip.Addr
		port int // 0: nenhuma conhecida
		open bool
	}
	var doors []*door
	w.mu.Lock()
	for _, e := range entries {
		k := w.list[e.IP]
		if k == nil || ttl[e.IP] > 0 {
			continue
		}
		d := &door{ip: e.IP}
		if open := basePorts(k.n.Ports); len(open) > 0 {
			d.port, d.open = open[0], !k.probedAt.Before(start) // a sondagem de agora já respondeu
		}
		doors = append(doors, d)
	}
	w.mu.Unlock()
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, d := range doors {
		if d.port == 0 || d.open {
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			d.open = w.Dial(ctx, d.ip, d.port)
		}()
	}
	wg.Wait()
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, d := range doors {
		switch k := w.list[d.ip]; {
		case k == nil || ctx.Err() != nil:
		case d.open:
			answered(k, 0)
		default:
			k.miss()
		}
	}
	return ups
}
