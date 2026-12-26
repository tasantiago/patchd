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

// deliveries: a entrega automática que parou sozinha (docs/entrega-automatica.md). As atualizações que foram no mesmo pedido param juntas, e
// vão num aviso só. Vai com o das campanhas pausadas: é o mesmo assunto para quem atende. A retomada que para de novo avisa de novo.
func (w *Watcher) deliveries(ctx context.Context, now time.Time) ([]message, error) {
	patches, apps, err := delivery.Review(ctx, w.Store, now)
	if err != nil {
		return nil, fmt.Errorf("entrega automática: %w", err)
	}
	list := delivery.Stops(patches, apps)
	keys := make([]string, len(list))
	for i, s := range list {
		keys[i] = stopKey(s)
	}
	idx, err := w.fresh(ctx, keys)
	if err != nil {
		return nil, err
	}
	fresh := make([]delivery.Stopped, len(idx))
	for i, k := range idx {
		fresh[i] = list[k]
	}
	var out []message
	for _, g := range delivery.Together(fresh) {
		s := g[0]
		m := message{kind: KindCampaigns, subject: "Entrega parada: " + s.Label}
		what, names, where, path := s.Label, "", "na página dela. Se os que já estavam com ela", DeliveryPath(s)
		if len(g) > 1 {
			what, where, path = fmt.Sprintf("%d atualizações", len(g)), "na lista de Patch. Se os que já estavam com elas", "/painel/patch"
			m.subject, names = "Entrega parada: "+what, "\n\nElas pararam juntas, e uma só pode ter segurado as outras:"
		}
		who, since := "", s.ApprovedAt
		for i, x := range g {
			m.keys = append(m.keys, stopKey(x))
			if len(g) > 1 && i < maxListed {
				names += "\n" + x.Label
			}
			who = delivery.Names(who, x.ApprovedBy)
			if x.ApprovedAt.Before(since) {
				since = x.ApprovedAt
			}
		}
		m.card = Card{
			Icon: "⏸️", Title: "Entrega automática pausada", Path: path,
			Summary: fmt.Sprintf("A instalação falhou em %d dos últimos %d computadores.", s.Failed, s.Total),
			Lines: []Line{
				{Icon: "📦", Code: what},
				{Icon: "⚠️", Label: "Motivo mais comum", Detail: shortDetail(s.Reason)},
				{Icon: "👤", Label: "Aprovação", Text: who, At: since},
			},
			Hint: "Confira as falhas antes de retomar a entrega. Ela também pode voltar sozinha se as instalações em andamento derem certo.",
		}
		if len(g) > 1 {
			m.card.Lines[0].Detail = "As atualizações foram enviadas juntas. A falha de uma delas pode ter pausado todo o lote."
			for _, x := range g[:min(len(g), maxListed)] {
				m.card.Lines = append(m.card.Lines, Line{Icon: "•", Code: x.Label})
			}
			m.card.More = max(0, len(g)-maxListed)
		}
		m.body = fmt.Sprintf("A entrega automática de %s parou sozinha: %d dos últimos %d computadores não conseguiram instalar.\n\nO motivo mais comum: %s%s\n\n"+
			"Quem aprovou: %s, em %s.\n\n"+
			"Os outros computadores não recebem até alguém retomar, %s conseguirem, a entrega volta sozinha.",
			what, s.Failed, s.Total, shortDetail(s.Reason), names+more(len(g)), who, stamp(since), where) + w.link(path)
		out = append(out, m)
	}
	return out, nil
}

// stopKey: o aviso de uma parada sai uma vez; retomada, a data muda.
func stopKey(s delivery.Stopped) string { return fmt.Sprintf("entrega:%s:%d", s.Label, s.Since.Unix()) }
