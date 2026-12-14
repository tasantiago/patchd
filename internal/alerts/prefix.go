package alerts

import (
	"context"
	"time"
)

// Prefixed: o Store de um segundo canal de avisos (docs/telegram.md). As chaves "já mandado"
// ganham o prefixo do canal: o e-mail e o Telegram guardam cada um as suas, e um canal que
// falha não dá o aviso por mandado no outro. O resto do Store é o mesmo.
type Prefixed struct {
	Store
	Prefix string // ex.: "telegram:"
}

func (p Prefixed) keys(in []string) []string {
	out := make([]string, len(in))
	for i, k := range in {
		out[i] = p.Prefix + k
	}
	return out
}

// NotificationsSent responde pelas chaves sem o prefixo (como o Watcher as conhece).
func (p Prefixed) NotificationsSent(ctx context.Context, keys []string) (map[string]bool, error) {
	got, err := p.Store.NotificationsSent(ctx, p.keys(keys))
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(got))
	for _, k := range keys {
		if got[p.Prefix+k] {
			out[k] = true
		}
	}
	return out, nil
}

// MarkNotificationsSent guarda as chaves com o prefixo.
func (p Prefixed) MarkNotificationsSent(ctx context.Context, keys []string, at time.Time) error {
	return p.Store.MarkNotificationsSent(ctx, p.keys(keys), at)
}
