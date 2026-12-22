// Package outage percebe a queda em massa (docs/telegram.md): muitos computadores do mesmo lugar
// que perdem o canal em tempo real quase juntos é rede ou energia, não gente desligando a máquina.
// Só a conta, sem relógio nem banco: quem chama diz quem está conectado agora e onde fica.
package outage

import (
	"cmp"
	"slices"
	"time"
)

const (
	// Gone: sem conexão há mais que isso, caiu. O canal reconecta a cada minuto.
	Gone = 3 * time.Minute
	// Window: quem estava conectado nesse tempo entra na conta do lugar.
	Window = 10 * time.Minute
	// MinDown e MinShare: quantos caem, e que parte do lugar, para ser queda em massa.
	MinDown  = 5
	MinShare = 0.6
	// Spread: os que contam caíram neste intervalo. Uma queda derruba todos quase juntos; o fim do
	// dia, um de cada vez.
	Spread = 2 * time.Minute
	// BackShare: a parte dos que caíram que volta para o lugar ser dado como de volta.
	BackShare = 0.6
	// Forget: a queda que não voltou nesse tempo sai da memória (o lugar fechou, mudou).
	Forget = 24 * time.Hour
)

// Event é uma queda que começou ou acabou.
type Event struct {
	Place   string
	Back    bool // voltou
	Down    []string
	Total   int       // os que estavam conectados no lugar
	Since   time.Time // quando o primeiro caiu
	Partial int       // ao voltar, e em Open: quantos ainda faltam
}

type open struct {
	down  []string
	total int
	since time.Time
}

// Tracker guarda quem estava conectado. Não é seguro para uso simultâneo.
type Tracker struct {
	seen map[string]time.Time
	open map[string]open
}

// together: o maior grupo que caiu dentro de Spread (ids em ordem de queda).
func (t *Tracker) together(ids []string) []string {
	var best []string
	for i, j := 0, 0; j < len(ids); j++ {
		for t.seen[ids[j]].Sub(t.seen[ids[i]]) > Spread {
			i++
		}
		if j-i+1 > len(best) {
			best = ids[i : j+1]
		}
	}
	return best
}

// Open: as quedas em curso, em ordem de lugar. Partial: quantos dos que caíram ainda faltam.
func (t *Tracker) Open(connected func(id string) bool) []Event {
	out := make([]Event, 0, len(t.open))
	for place, o := range t.open {
		e := Event{Place: place, Down: o.down, Total: o.total, Since: o.since}
		for _, id := range o.down {
			if !connected(id) {
				e.Partial++
			}
		}
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Event) int { return cmp.Compare(a.Place, b.Place) })
	return out
}

// Step faz uma passada (uma por minuto). places: o lugar de cada máquina ("" não conta).
// planned: a máquina foi desligada ou reiniciada pela TI; não é queda.
func (t *Tracker) Step(now time.Time, places map[string]string, connected, planned func(id string) bool) []Event {
	if t.seen == nil {
		t.seen, t.open = map[string]time.Time{}, map[string]open{}
	}
	base, down := map[string]int{}, map[string][]string{}
	for id, place := range places {
		if place == "" {
			continue
		}
		if connected(id) {
			t.seen[id] = now
			base[place]++
			continue
		}
		last, ok := t.seen[id]
		if !ok {
			continue
		}
		if planned(id) || now.Sub(last) > Window {
			// O desligado de propósito, e o que caiu faz tempo (sozinho, ou no fim do dia), não contam.
			if _, isOpen := t.open[place]; !isOpen || planned(id) {
				delete(t.seen, id)
			}
			continue
		}
		base[place]++
		if now.Sub(last) >= Gone {
			down[place] = append(down[place], id)
		}
	}
	var out []Event
	for place, o := range t.open {
		missing := 0
		for _, id := range o.down {
			if !connected(id) {
				missing++
			}
		}
		if back := len(o.down) - missing; float64(back) >= BackShare*float64(len(o.down)) {
			out = append(out, Event{Place: place, Back: true, Down: o.down, Total: o.total, Since: o.since, Partial: missing})
			delete(t.open, place)
		} else if now.Sub(o.since) > Forget {
			delete(t.open, place)
		}
	}
	for place, ids := range down {
		slices.SortFunc(ids, func(a, b string) int { return cmp.Or(t.seen[a].Compare(t.seen[b]), cmp.Compare(a, b)) })
		ids = t.together(ids)
		if _, already := t.open[place]; already || len(ids) < MinDown || float64(len(ids)) < MinShare*float64(base[place]) {
			continue
		}
		if slices.ContainsFunc(out, func(e Event) bool { return e.Place == place }) {
			continue // acabou de voltar: os que faltam não são outra queda
		}
		o := open{down: ids, total: base[place], since: t.seen[ids[0]]}
		t.open[place] = o
		out = append(out, Event{Place: place, Down: ids, Total: o.total, Since: o.since})
	}
	slices.SortFunc(out, func(a, b Event) int { return cmp.Compare(a.Place, b.Place) })
	return out
}
