package helpdesk

import (
	"cmp"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// Os números do atendimento (docs/pedir-ajuda.md): quanto chega, de quê, de onde e quando, e em
// quanto tempo a TI responde. A conta é sobre os pedidos abertos no período.

// StatRow: uma linha de um recorte (um assunto, um lugar, uma pessoa da TI).
type StatRow struct {
	Key      string
	N        int
	Resolved int
	N2       int // passaram pelo N2
	Returned int // a pessoa disse que não resolveu
	Rated    int // a pessoa disse o que achou
	Good     int // e gostou
	// ToResolve: o tempo do meio entre o pedido e o encerramento. 0: nenhum resolvido.
	ToResolve time.Duration
}

// Stats: os números de um período.
type Stats struct {
	StatRow            // o total
	Canceled, Open int // a pessoa encerrou; ainda abertos
	Phone          int // abertos pela TI, por quem ligou: ficam fora dos tempos de espera
	Taken          int // alguém assumiu
	TakenInHour    int // e em até uma hora
	ToTake         time.Duration
	Categories     []StatRow
	Places         []StatRow
	Agents         []StatRow // por quem resolveu
	Hours          [24]int
	Weekdays       [7]int // domingo = 0
}

// Percent: a parte n do total, arredondada; 0 sem total.
func Percent(n, total int) int {
	if total <= 0 {
		return 0
	}
	return (200*n + total) / (2 * total)
}

// Summarize conta os pedidos. evs: as linhas Escalate e Unsolved deles (as outras não contam); place:
// o lugar do pedido ("" quando não se sabe); loc: o fuso dos horários.
func Summarize(list []Ticket, evs []Event, place func(Ticket) string, loc *time.Location) Stats {
	up, back := map[int64]bool{}, map[int64]bool{}
	for _, e := range evs {
		switch e.Kind {
		case Escalate:
			up[e.TicketID] = true
		case Unsolved:
			back[e.TicketID] = true
		}
	}
	var s Stats
	all, cats, places, agents := group{}, groups{}, groups{}, groups{}
	var take []time.Duration
	for _, t := range list {
		n2, returned := up[t.ID] || t.Level == 2, back[t.ID]
		all.add(t, n2, returned)
		cats.of(t.Category).add(t, n2, returned)
		if p := place(t); p != "" {
			places.of(p).add(t, n2, returned)
		}
		if t.State == protocol.HelpDone && t.ClosedBy != "" {
			agents.of(t.ClosedBy).add(t, n2, returned)
		}
		switch {
		case t.State == protocol.HelpCancelled:
			s.Canceled++
		case protocol.HelpOpen(t.State):
			s.Open++
		}
		if t.OpenedBy != "" { // quem atendeu a ligação já estava com ele: não houve espera
			s.Phone++
		} else if t.AssignedAt != nil {
			d := max(t.AssignedAt.Sub(t.CreatedAt), 0)
			take = append(take, d)
			if s.Taken++; d <= time.Hour {
				s.TakenInHour++
			}
		}
		at := t.CreatedAt.In(loc)
		s.Hours[at.Hour()]++
		s.Weekdays[at.Weekday()]++
	}
	s.StatRow, s.ToTake = all.row(""), median(take)
	s.Categories, s.Places, s.Agents = cats.rows(), places.rows(), agents.rows()
	return s
}

type group struct {
	StatRow
	times []time.Duration
}

func (g *group) add(t Ticket, n2, returned bool) {
	g.N++
	if n2 {
		g.N2++
	}
	if returned {
		g.Returned++
	}
	if t.Rating != "" {
		g.Rated++
		if t.Rating == protocol.HelpGood {
			g.Good++
		}
	}
	if t.State == protocol.HelpDone {
		g.Resolved++
		if t.ClosedAt != nil {
			g.times = append(g.times, max(t.ClosedAt.Sub(t.CreatedAt), 0))
		}
	}
}

func (g *group) row(key string) StatRow {
	r := g.StatRow
	r.Key, r.ToResolve = key, median(g.times)
	return r
}

type groups map[string]*group

func (m groups) of(key string) *group {
	if m[key] == nil {
		m[key] = &group{}
	}
	return m[key]
}

// rows: do que mais pediu ao que menos pediu.
func (m groups) rows() []StatRow {
	out := make([]StatRow, 0, len(m))
	for k, g := range m {
		out = append(out, g.row(k))
	}
	slices.SortFunc(out, func(a, b StatRow) int { return cmp.Or(cmp.Compare(b.N, a.N), cmp.Compare(a.Key, b.Key)) })
	return out
}

// median: o tempo do meio (com um número par, a média dos dois do meio). Um pedido esquecido por uma
// semana não estraga o número, como estragaria a média.
func median(d []time.Duration) time.Duration {
	if len(d) == 0 {
		return 0
	}
	slices.Sort(d)
	if n := len(d); n%2 == 0 {
		return (d[n/2-1] + d[n/2]) / 2
	}
	return d[len(d)/2]
}

// Peak: as três horas seguidas em que mais chegam pedidos, e quantos. n = 0 sem nenhum.
func (s Stats) Peak() (from, to, n int) {
	for h := 0; h+3 <= 24; h++ {
		if k := s.Hours[h] + s.Hours[h+1] + s.Hours[h+2]; k > n {
			from, to, n = h, h+3, k
		}
	}
	return from, to, n
}
