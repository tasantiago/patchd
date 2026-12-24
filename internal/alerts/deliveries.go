package alerts

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/delivery"
)

// DeliveryPath: a página de uma entrega no painel.
func DeliveryPath(s delivery.Stopped) string {
	if s.App != "" {
		if app, mac := strings.CutSuffix(s.App, "/macos"); mac {
			return "/painel/macs/programas?" + url.Values{"q": {app}}.Encode()
		}
		return "/painel/patch/programa?" + url.Values{"app": {s.App}}.Encode()
	}
	return "/painel/patch/item?" + url.Values{"id": {s.Item}, "fix": {s.FixedIn}}.Encode()
}

// deliveries: um aviso por entrega automática que parou sozinha (docs/entrega-automatica.md). Vai com o das campanhas pausadas: é o mesmo
// assunto para quem atende. A retomada que para de novo avisa de novo.
func (w *Watcher) deliveries(ctx context.Context, now time.Time) ([]message, error) {
	list, err := delivery.Held(ctx, w.Store, now)
	if err != nil {
		return nil, fmt.Errorf("entrega automática: %w", err)
	}
	keys := make([]string, len(list))
	for i, s := range list {
		keys[i] = fmt.Sprintf("entrega:%s:%d", s.Label, s.Since.Unix())
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil {
		return nil, err
	}
	var out []message
	for _, i := range idx {
		s := list[i]
		out = append(out, message{kind: KindCampaigns, subject: "Entrega parada: " + s.Label, keys: []string{keys[i]},
			body: fmt.Sprintf("A entrega automática de %s parou sozinha: %d dos últimos %d computadores não conseguiram instalar.\n\nO motivo mais comum: %s\n\nOs outros computadores não recebem até alguém retomar, na página dela.",
				s.Label, s.Failed, s.Total, shortDetail(s.Reason)) + w.link(DeliveryPath(s))})
	}
	return out, nil
}
