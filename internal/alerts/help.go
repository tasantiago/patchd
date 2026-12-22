package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// help: um e-mail com os pedidos de ajuda que ninguém assumiu. O texto da pessoa fica no painel
// (pode ter dado pessoal, e o e-mail se encaminha); aqui vão o assunto, a pessoa e o computador.
func (w *Watcher) help(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.HelpTickets(ctx, store.HelpFilter{Open: true, Since: now.Add(-deviceRecent), Limit: 200})
	if err != nil {
		return nil, fmt.Errorf("pedidos de ajuda: %w", err)
	}
	var news []helpdesk.Ticket
	var keys []string
	for _, t := range list {
		if t.State == protocol.HelpNew {
			k := fmt.Sprintf("ajuda:%d", t.ID)
			if t.Level == 2 { // encaminhado ao N2: outra equipe precisa saber
				k = fmt.Sprintf("ajuda-n2:%d", t.ID)
			}
			news, keys = append(news, t), append(keys, k)
		}
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	names, err := w.machineNames(ctx)
	if err != nil {
		return nil, err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d pedido(s) de ajuda esperando alguém assumir:\n", len(idx))
	var mk []string
	for n, i := range idx {
		t := news[i]
		mk = append(mk, keys[i])
		if n < maxListed {
			n2 := ""
			if t.Level == 2 {
				n2 = " · N2"
			}
			fmt.Fprintf(&b, "\n- nº %d%s · %s · %s · %s · %s", t.ID, n2, protocol.HelpCategoryLabel(t.Category), oneLine(cmp.Or(t.Person, t.Account), 80),
				cmp.Or(names[t.MachineID], short(t.MachineID)), stamp(t.CreatedAt))
		}
	}
	b.WriteString(more(len(idx)))
	b.WriteString(w.link("/painel/atendimento"))
	return []message{{kind: KindHelp, subject: fmt.Sprintf("%d pedido(s) de ajuda", len(idx)), body: b.String(), keys: mk}}, nil
}
