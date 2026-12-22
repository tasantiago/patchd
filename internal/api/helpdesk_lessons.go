package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// "Já resolvido assim" e os computadores que mais pedem ajuda (docs/pedir-ajuda.md): o que a equipe
// já aprendeu, na frente de quem atende.

const (
	lessonsSince = 365 * 24 * time.Hour
	lessonsMax   = 3
	lessonsRead  = 300 // pedidos resolvidos do assunto, os mais novos
	// repeatMin: a partir de quantos pedidos em 30 dias o computador entra na lista.
	repeatMin   = 3
	repeatShown = 8
)

// helpLessons: como pedidos parecidos com este foram resolvidos.
func (a *api) helpLessons(ctx context.Context, t helpdesk.Ticket) ([]helpdesk.Lesson, error) {
	list, err := a.store.HelpTickets(ctx, store.HelpFilter{Closed: true, Since: a.now().Add(-lessonsSince), Limit: 2000})
	if err != nil {
		return nil, err
	}
	var ids []int64
	at := map[int64]int{}
	var solved []helpdesk.Solved
	for _, x := range list {
		if x.State != protocol.HelpDone || x.Category != t.Category || x.ID == t.ID || len(ids) >= lessonsRead {
			continue
		}
		at[x.ID], ids, solved = len(solved), append(ids, x.ID), append(solved, helpdesk.Solved{Ticket: x})
	}
	if len(ids) == 0 {
		return nil, nil
	}
	evs, err := a.store.HelpEvents(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, e := range evs { // em ordem: fica o último "resolver" de cada um
		if e.Kind == helpdesk.Resolve {
			solved[at[e.TicketID]].Fix = e.Text
		}
	}
	return helpdesk.Similar(t, solved, lessonsMax), nil
}

type helpLessonRow struct {
	Fix, When, By, Href, Use string
	ID                       int64
	Times                    int
	Same                     bool
}

func (a *api) lessonRows(ticket int64, l []helpdesk.Lesson) []helpLessonRow {
	var out []helpLessonRow
	for _, x := range l {
		out = append(out, helpLessonRow{Fix: x.Fix, When: a.stamp(x.At), By: x.By, ID: x.ID, Times: x.Times, Same: x.Same,
			Href: fmt.Sprintf("/painel/atendimento/%d", x.ID), Use: fmt.Sprintf("/painel/atendimento/%d?como=%d#atender", ticket, x.ID)})
	}
	return out
}

type helpRepeat struct {
	Machine, Href, Place, What string
	N                          int
}

// helpRepeats: os computadores que mais pediram ajuda na lista (30 dias): atender de novo o mesmo
// caso custa mais que trocar a peça.
func (a *api) helpRepeats(list []helpdesk.Ticket, where map[string]equip) []helpRepeat {
	count, cats := map[string]int{}, map[string]map[string]int{}
	for _, t := range list {
		if t.MachineID == "" {
			continue
		}
		if cats[t.MachineID] == nil {
			cats[t.MachineID] = map[string]int{}
		}
		count[t.MachineID]++
		cats[t.MachineID][t.Category]++
	}
	var out []helpRepeat
	for id, n := range count {
		if n < repeatMin {
			continue
		}
		e := where[id]
		top, most := "", 0
		for _, c := range protocol.HelpCategories {
			if k := cats[id][c.ID]; k > most {
				top, most = c.Label, k
			}
		}
		out = append(out, helpRepeat{Machine: cmp.Or(e.Name, short(id)), Href: machinePath(id) + "?aba=tempo", Place: placeOf(e), What: top, N: n})
	}
	slices.SortFunc(out, func(x, y helpRepeat) int { return cmp.Or(cmp.Compare(y.N, x.N), cmp.Compare(x.Machine, y.Machine)) })
	return out[:min(len(out), repeatShown)]
}
