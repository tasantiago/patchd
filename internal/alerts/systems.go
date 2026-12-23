package alerts

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// systemRecent: a queda mais velha que isto não é novidade (o e-mail acabou de ser ligado).
const systemRecent = 6 * time.Hour

// systems: um e-mail com os sistemas que caíram e os que voltaram. A volta só se conta de quem se contou a
// queda; a queda que começou e acabou entre duas passadas sai já com a duração.
func (w *Watcher) systems(ctx context.Context, now time.Time) ([]message, error) {
	list, err := w.Store.SystemOutages(ctx, now.Add(-systemRecent), 200)
	if err != nil {
		return nil, fmt.Errorf("sistemas da instituição: %w", err)
	}
	if len(list) == 0 {
		return nil, nil
	}
	fell, back := func(o store.SystemOutage) string { return fmt.Sprintf("sistema:%d:fora", o.ID) }, func(o store.SystemOutage) string { return fmt.Sprintf("sistema:%d:voltou", o.ID) }
	var keys []string
	for _, o := range list {
		keys = append(keys, fell(o), back(o))
	}
	sent, err := w.sent.Sent(ctx, w.Store, keys)
	if err != nil {
		return nil, err
	}
	var down, up strings.Builder
	var names, downKeys, upKeys []string
	for _, o := range list {
		switch {
		case o.Planned: // dentro da manutenção programada: ninguém se surpreende
		case o.End == nil && !sent[fell(o)] && now.Sub(o.Start) < systemRecent:
			fmt.Fprintf(&down, "\n- %s · desde %s · %s", oneLine(o.Name, 80), stamp(o.Start), oneLine(o.Reason, 200))
			names, downKeys = append(names, o.Name), append(downKeys, fell(o))
		case o.End != nil && !sent[back(o)] && (sent[fell(o)] || now.Sub(*o.End) < 10*time.Minute):
			fmt.Fprintf(&up, "\n- %s · voltou em %s, depois de %d min · %s", oneLine(o.Name, 80), stamp(*o.End), int(o.End.Sub(o.Start).Minutes()), oneLine(o.Reason, 200))
			upKeys = append(upKeys, back(o))
		}
	}
	var out []message
	if len(downKeys) > 0 {
		subject := "🔴 " + oneLine(names[0], 80) + " está fora do ar"
		if len(names) > 1 {
			subject = fmt.Sprintf("🔴 %d sistemas estão fora do ar", len(names))
		}
		out = append(out, message{kind: KindSystems, subject: subject, body: "Fora do ar agora:\n" + down.String() + w.link("/painel/sistemas"), keys: downKeys})
	}
	if len(upKeys) > 0 {
		out = append(out, message{kind: KindSystems, subject: fmt.Sprintf("🟢 %d sistema(s) de volta", len(upKeys)), body: "De volta ao ar:\n" + up.String() + w.link("/painel/sistemas"), keys: upKeys})
	}
	return out, nil
}
