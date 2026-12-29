// Package biosauto decide quando o patchd pode mexer na BIOS sem ninguém pedir na hora (docs/bios-rotacao.md): um computador de cada modelo antes dos
// outros, um limite por dia, e a parada quando começa a dar errado. Uma senha errada repetida trava a placa: por isso a parada só sai com uma pessoa.
package biosauto

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// O que uma tentativa automática deu.
const (
	Waiting = "esperando" // pedida, sem resposta
	Good    = "certo"
	Bad     = "errado" // a BIOS recusou, ou ninguém sabe se gravou
)

// All é o escopo da parada geral. Os outros são o nome de um modelo.
const All = ""

const (
	window   = 7 * 24 * time.Hour
	day      = 24 * time.Hour
	badMany  = 3  // tantas falhas em window param tudo...
	badShare = 20 // ...se forem ao menos uma em cada vinte
)

// Attempt é uma mudança que o patchd pediu sozinho.
type Attempt struct {
	Model, Outcome string
	At             time.Time // quando foi pedida
}

// Hold é uma parada guardada. ResumedAt depois de HeldAt: alguém a soltou, e o que falhou antes disso não conta mais.
type Hold struct {
	Scope, Reason     string
	HeldAt, ResumedAt time.Time
	ResumedBy         string
}

// On: continua parado.
func (h Hold) On() bool { return !h.HeldAt.IsZero() && !h.ResumedAt.After(h.HeldAt) }

// Stop é uma parada nova, a guardar e a avisar.
type Stop struct{ Scope, Reason string }

// Gate é a conta de uma passada.
type Gate struct {
	held    map[string]bool
	good    map[string]bool // modelos em que já deu certo
	waiting map[string]int
	left    int
}

// Judge olha as tentativas e as paradas. stops: as que começam agora, já valendo no Gate.
func Judge(attempts []Attempt, holds []Hold, perDay int, now time.Time) (g *Gate, stops []Stop) {
	g = &Gate{held: map[string]bool{}, good: map[string]bool{}, waiting: map[string]int{}, left: perDay}
	resumed := map[string]time.Time{}
	for _, h := range holds {
		g.held[h.Scope] = h.On()
		resumed[h.Scope] = h.ResumedAt
	}
	bad, total, badIn := 0, 0, map[string]int{}
	for _, a := range attempts {
		if a.Outcome == Waiting || now.Sub(a.At) < day {
			g.left--
		}
		if a.Outcome == Waiting {
			g.waiting[a.Model]++
			continue
		}
		if !a.At.After(resumed[All]) {
			continue
		}
		if a.At.After(resumed[a.Model]) { // solta, cada modelo recomeça por um computador
			if a.Outcome == Good {
				g.good[a.Model] = true
			} else {
				badIn[a.Model]++
			}
		}
		if now.Sub(a.At) < window {
			total++
			if a.Outcome == Bad {
				bad++
			}
		}
	}
	for m, n := range badIn {
		if !g.good[m] && !g.held[m] && m != All {
			g.held[m] = true
			stops = append(stops, Stop{m, fmt.Sprintf("a primeira tentativa neste modelo deu errado (%d de %d)", n, n)})
		}
	}
	if bad >= badMany && bad*badShare >= total && !g.held[All] {
		g.held[All] = true
		stops = append(stops, Stop{All, fmt.Sprintf("%d de %d deram errado nos últimos 7 dias", bad, total)})
	}
	slices.SortFunc(stops, func(a, b Stop) int { return cmp.Compare(a.Scope, b.Scope) })
	return g, stops
}

// Por que um computador ainda não vai.
const (
	WhyStopped = "a troca automática está parada: alguém precisa ver o que falhou e mandar continuar"
	WhyModel   = "parada neste modelo: a primeira tentativa deu errado"
	WhyFirst   = "o primeiro computador deste modelo ainda não respondeu"
	WhyLimit   = "fica para depois: o limite do dia já foi usado"
)

// Take pede a vez de um computador do modelo. why vazio: pode ir, e já está na conta.
func (g *Gate) Take(model string) (why string) {
	if why = g.Why(model); why == "" {
		g.waiting[model]++
		g.left--
	}
	return why
}

// Why é o Take sem gastar a vez.
func (g *Gate) Why(model string) string {
	switch {
	case g.held[All]:
		return WhyStopped
	case g.held[model]:
		return WhyModel
	case !g.good[model] && g.waiting[model] > 0:
		return WhyFirst
	case g.left <= 0:
		return WhyLimit
	}
	return ""
}

// Release devolve a vez de um computador que não chegou a ir.
func (g *Gate) Release(model string) {
	g.waiting[model]--
	g.left++
}

// Left: quantos ainda cabem hoje.
func (g *Gate) Left() int { return max(g.left, 0) }
