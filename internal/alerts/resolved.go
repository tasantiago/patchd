package alerts

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/store"
)

// resolved: o que este canal avisou e já passou: o alerta de desempenho que fechou e a proteção
// que voltou. Um aviso só. O que ninguém tinha avisado não se comenta.
func (w *Watcher) resolved(ctx context.Context, now time.Time) ([]message, error) {
	type cand struct {
		alerted, key, machine, line, path string
		at                                time.Time
	}
	var all []cand
	if w.on(KindPerf) {
		l, err := w.Store.PerfAlerts(ctx, store.PerfAlertFilter{ClosedSince: now.Add(-perfRecent), Limit: 5000})
		if err != nil {
			return nil, fmt.Errorf("resolvidos: %w", err)
		}
		for _, a := range l {
			if a.ClosedAt == nil || now.Sub(*a.ClosedAt) > perfRecent {
				continue
			}
			line := perfMetricLabel(a.Metric, a.Target) + " de volta ao normal"
			if a.CloseBy != "" {
				line = perfMetricLabel(a.Metric, a.Target) + ": alerta fechado por " + oneLine(a.CloseBy, 60)
			}
			all = append(all, cand{fmt.Sprintf("desempenho:%d", a.ID), fmt.Sprintf("desempenho-fim:%d", a.ID), a.MachineID, line, "/painel/alertas", *a.ClosedAt})
		}
	}
	if w.on(KindDevices) {
		// Do mais novo para o mais velho: a volta de uma conferência fica à espera da piora
		// anterior dela, que é a que o canal avisou.
		l, err := w.Store.PostureEvents(ctx, store.PostureEventFilter{Since: now.Add(-7 * 24 * time.Hour), Limit: 5000})
		if err != nil {
			return nil, fmt.Errorf("resolvidos: %w", err)
		}
		back, newest := map[string]store.PostureEvent{}, map[string]bool{}
		for _, e := range l {
			k := e.MachineID + "|" + e.Check
			if !newest[k] {
				newest[k] = true
				if !e.Worse && e.To == posture.OK && now.Sub(e.At) <= deviceRecent {
					back[k] = e
				}
				continue
			}
			if b, ok := back[k]; ok && e.Worse {
				label := e.Check
				if c, ok := posture.ByID(e.Check); ok {
					label = c.Label
				}
				all = append(all, cand{fmt.Sprintf("dispositivo:%d", e.ID), fmt.Sprintf("dispositivo-fim:%d", b.ID), e.MachineID, label + " em ordem de novo", "/painel/seguranca", b.At})
				delete(back, k)
			}
		}
	}
	if w.on(KindDevices) {
		l, err := w.Store.AntivirusAlerts(ctx, store.AntivirusFilter{ClosedSince: now.Add(-deviceRecent), Limit: 5000})
		if err != nil {
			return nil, fmt.Errorf("resolvidos: %w", err)
		}
		for _, a := range l {
			if a.Fixed {
				all = append(all, cand{antivirusKey(a), antivirusKey(a) + ":fim", a.MachineID, "Antivírus rodando de novo", antivirusPath, *a.ClosedAt})
			}
		}
	}
	keys := make([]string, 0, 2*len(all))
	for _, c := range all {
		keys = append(keys, c.alerted, c.key)
	}
	sent, err := w.sent.Sent(ctx, w.Store, keys)
	if err != nil {
		return nil, err
	}
	var mk []string
	var names map[string]string
	card := Card{Icon: "✅"}
	var b strings.Builder
	for _, c := range all {
		if !sent[c.alerted] || sent[c.key] {
			continue
		}
		if names == nil {
			if names, err = w.machineNames(ctx); err != nil {
				return nil, err
			}
		}
		if card.Path == "" {
			card.Path = c.path
		} else if card.Path != c.path {
			card.Path = "/painel/"
		}
		if len(mk) < maxListed {
			card.Lines = append(card.Lines, Line{Icon: "💻", Label: cmp.Or(names[c.machine], short(c.machine)), Text: c.line, At: c.at})
			fmt.Fprintf(&b, "\n- %s · %s", cmp.Or(names[c.machine], short(c.machine)), c.line)
		}
		mk = append(mk, c.key)
	}
	if len(mk) == 0 {
		return nil, nil
	}
	card.Title = counted(len(mk), "alerta encerrado", "alertas encerrados")
	card.More = max(0, len(mk)-maxListed)
	b.WriteString(more(len(mk)))
	return []message{{kind: "resolvido", card: card, subject: fmt.Sprintf("✅ %d resolvido(s)", len(mk)), body: strings.TrimPrefix(b.String(), "\n"), keys: mk}}, nil
}
