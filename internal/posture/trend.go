package posture

import (
	"slices"
	"time"
)

// A evolução (docs/seguranca-dispositivos.md): o servidor guarda cada mudança, então dá para voltar
// do resultado de agora, mudança por mudança, e saber como o parque estava em cada dia.

// Past é uma mudança do histórico: até At, a conferência da máquina estava em From.
type Past struct {
	Machine, Check string
	At             time.Time
	From           Level
}

// Moment: quantas máquinas tinham problema grave ou só ponto de atenção num instante.
type Moment struct {
	At        time.Time
	Bad, Warn int
}

// Trend refaz a contagem em cada instante de days (em ordem crescente). now: os resultados de agora de cada
// máquina. past: as mudanças, em qualquer ordem. first: em cada conferência, quantas máquinas tinham
// problema (grave ou atenção) no primeiro instante. A máquina que entrou depois conta como estava na
// primeira vez; o que não é conferido hoje (desligado nos Parâmetros, não se aplica) fica de fora.
func Trend(now map[string][]Result, past []Past, days []time.Time) (out []Moment, first map[string]int) {
	level := map[string]map[string]Level{}
	worst := map[string]Level{}
	count := map[Level]int{}
	first = map[string]int{}
	for id, list := range now {
		m := make(map[string]Level, len(list))
		for _, r := range list {
			m[r.Check.ID] = r.Level
		}
		level[id], worst[id] = m, worstOf(m)
		count[worst[id]]++
	}
	past = slices.Clone(past)
	slices.SortStableFunc(past, func(a, b Past) int { return b.At.Compare(a.At) }) // da mais nova para a mais velha
	out = make([]Moment, len(days))
	i := 0
	for d := len(days) - 1; d >= 0; d-- {
		for ; i < len(past) && past[i].At.After(days[d]); i++ {
			p := past[i]
			m := level[p.Machine]
			if _, ok := m[p.Check]; !ok {
				continue
			}
			m[p.Check] = p.From
			count[worst[p.Machine]]--
			worst[p.Machine] = worstOf(m)
			count[worst[p.Machine]]++
		}
		out[d] = Moment{At: days[d], Bad: count[Bad], Warn: count[Warn]}
	}
	for _, m := range level {
		for id, l := range m {
			if l == Bad || l == Warn {
				first[id]++
			}
		}
	}
	return out, first
}

func worstOf(m map[string]Level) Level {
	w := NA
	for _, l := range m {
		if l.Rank() < w.Rank() {
			w = l
		}
	}
	return w
}
