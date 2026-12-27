package api

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// A troca de computador (docs/provisionamento.md): o novo substitui um que já está no parque. A pessoa, o lugar e os programas do setor vêm do antigo, a
// entrega compara os dois, e o antigo que continua sendo usado depois da troca aparece.

const (
	// stillUsedAfter: o antigo que falou depois disso, contado da entrega, continua em uso. Antes, ele só está sendo recolhido.
	stillUsedAfter = 24 * time.Hour
	// stillUsedFor: até quando a troca é notícia.
	stillUsedFor  = 90 * 24 * time.Hour
	maxStillInUse = 20
)

// replaced acha o computador que a pessoa escreveu, pelo tombo, pela série ou pelo nome. known: o registro que o formulário já trazia; vale se ainda for ele,
// porque o nome pode ser de dois registros do mesmo equipamento. problem: a frase para a tela.
func (a *api) replaced(ctx context.Context, text, known string) (e *equip, problem string, err error) {
	text = provision.Line(text)
	if text == "" {
		return nil, "", nil
	}
	all, err := a.fleetEquip(ctx)
	if err != nil {
		return nil, "", err
	}
	for i := range all {
		if known != "" && all[i].ID == known && (strings.EqualFold(all[i].Name, text) || strings.EqualFold(firstLabel(all[i].Name), text) || text == known) {
			return &all[i], "", nil
		}
	}
	hits, _ := provisionFind(all, nil, text)
	switch {
	case len(hits) == 1:
		return &hits[0], "", nil
	case len(hits) == 0:
		return nil, "o computador antigo, “" + text + "”, não está no parque: escreva o tombo, a série ou o nome dele, ou deixe em branco", nil
	}
	return nil, "mais de um computador combina com “" + text + "”, o antigo: escreva o nome inteiro ou a série (" + equipNames(hits) + ")", nil
}

// takePlace põe a ficha no lugar do computador antigo: o destino, se ninguém disse outro, e quem usa.
func takePlace(o *provision.Order, old equip) {
	o.ReplacesID, o.Replaces = old.ID, previousText(old)
	if o.Unit == "" && o.Building == "" && o.Room == "" {
		o.Unit, o.Building, o.Room = old.Asset.Unit, old.Asset.Building, old.Asset.Room
	}
	if who := whoUses(old); o.Person == "" && len(who) == 1 && len([]rune(who[0])) <= provision.MaxPerson {
		o.Person = who[0]
	}
}

// before: o registro com que se compara o computador na entrega: o do que ele substitui; sem troca, o dele mesmo antes de formatar.
func before(o provision.Order) string { return cmp.Or(o.ReplacesID, o.MachineID) }

type stillInUse struct {
	Name, Href, New, NewHref, When, Seen, Who, Prepare string
}

// replacedStillInUse: os que já foram trocados e continuam falando. orders: as fichas, as encerradas entre elas.
func (a *api) replacedStillInUse(all map[string]equip, orders []provision.Order) (out []stillInUse) {
	now := a.now()
	for _, o := range orders {
		old, ok := all[o.ReplacesID]
		if !ok || o.State != provision.Delivered || o.ClosedAt == nil || o.Delivery != nil && o.Delivery.Old == provision.OldStays || now.Sub(*o.ClosedAt) > stillUsedFor || old.LastSeen.Sub(*o.ClosedAt) < stillUsedAfter {
			continue
		}
		// Ele já ganhou outra ficha: foi recolhido, e está sendo preparado para outra pessoa.
		if slices.ContainsFunc(orders, func(x provision.Order) bool {
			return (x.MachineID == old.ID || x.NewMachineID == old.ID) && x.State != provision.Canceled && x.CreatedAt.After(*o.ClosedAt)
		}) {
			continue
		}
		out = append(out, stillInUse{Name: cmp.Or(old.Name, short(old.ID)), Href: machinePath(old.ID), New: o.Hostname, NewHref: provisionPath(o.ID), When: a.stamp(*o.ClosedAt), Seen: ago(now.Sub(old.LastSeen)),
			Who: strings.Join(whoUses(old), ", "), Prepare: provisionHref + "/nova?maquina=" + old.ID})
		if len(out) == maxStillInUse {
			break
		}
	}
	return out
}

// replacedBy: a ficha que troca este computador, aberta antes, e a mais nova entre as entregues (nil: nenhuma).
func (a *api) replacedBy(ctx context.Context, id string) (*provision.Order, error) {
	l, err := a.store.ProvisionOrders(ctx, store.ProvisionFilter{Replaces: id, Limit: 20})
	if err != nil {
		return nil, err
	}
	for _, o := range l {
		if o.State != provision.Canceled {
			return &o, nil
		}
	}
	return nil, nil
}

// replacedLine: a troca, numa frase, para a página do computador antigo e para o robô.
func (a *api) replacedLine(o provision.Order) string {
	if o.State == provision.Delivered && o.ClosedAt != nil {
		return fmt.Sprintf("Trocado pelo %s em %s", o.Hostname, a.stamp(*o.ClosedAt))
	}
	return fmt.Sprintf("Vai ser trocado pelo %s (ficha nº %d)", o.Hostname, o.ID)
}
