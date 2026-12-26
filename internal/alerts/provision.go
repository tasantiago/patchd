package alerts

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/provision"
	"github.com/tasantiago/patchd/internal/store"
)

// KindProvision: um computador espera autorização para formatar, voltou formatado ou foi entregue (docs/provisionamento.md). No canal, quem manda é o robô,
// numa mensagem por computador que se atualiza.
const KindProvision = "provisionamento"

// provisioning: um e-mail com as fichas que mudaram de situação.
func (w *Watcher) provisioning(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.ProvisionOrders(ctx, store.ProvisionFilter{Since: now.Add(-deviceRecent), Limit: 500})
	if err != nil {
		return nil, fmt.Errorf("provisionamento: %w", err)
	}
	what := map[string]string{provision.Prepared: "espera autorização para formatar", provision.Installed: "voltou formatado, falta entregar", provision.Delivered: "entregue"}
	var news []provision.Order
	var keys []string
	for _, o := range list {
		if what[o.State] != "" {
			news, keys = append(news, o), append(keys, fmt.Sprintf("provisionamento:%d:%s", o.ID, o.State))
		}
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil || len(idx) == 0 {
		return nil, err
	}
	var b strings.Builder
	b.WriteString("Computadores em provisionamento:\n")
	var mk []string
	for n, i := range idx {
		o := news[i]
		mk = append(mk, keys[i])
		if n < maxListed {
			fmt.Fprintf(&b, "\n- %s: %s · %s", o.Hostname, what[o.State], o.ImageName)
			if o.Unit != "" {
				b.WriteString(" · " + oneLine(o.Unit, 80))
			}
		}
	}
	b.WriteString(more(len(idx)))
	b.WriteString(w.link("/painel/provisionamento"))
	return []message{{kind: KindProvision, subject: fmt.Sprintf("provisionamento: %d novidade(s)", len(idx)), body: b.String(), keys: mk}}, nil
}
