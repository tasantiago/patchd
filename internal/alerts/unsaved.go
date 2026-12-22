package alerts

import (
	"context"
	"sync"
	"time"
)

// Sent é o registro do que já foi mandado (a tabela notifications_sent).
type Sent interface {
	NotificationsSent(ctx context.Context, keys []string) (map[string]bool, error)
	MarkNotificationsSent(ctx context.Context, keys []string, at time.Time) error
}

// Unsaved lembra, na memória, os avisos que saíram e o banco não conseguiu guardar. Com o banco só
// de leitura (o disco cheio), a leitura funciona e a gravação não: sem isto, o mesmo aviso sairia de
// novo a cada passada. O valor zero está pronto.
type Unsaved struct {
	mu   sync.Mutex
	keys map[string]time.Time
}

// maxUnsaved: o teto da memória. Acima dele, os que sobram podem se repetir.
const maxUnsaved = 20000

// Sent responde quais das chaves já saíram, com as que o banco não guardou, e tenta guardá-las de
// novo.
func (u *Unsaved) Sent(ctx context.Context, st Sent, keys []string) (map[string]bool, error) {
	u.flush(ctx, st)
	got, err := st.NotificationsSent(ctx, keys)
	if err != nil {
		return nil, err
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.keys) == 0 {
		return got, nil
	}
	out := make(map[string]bool, len(got))
	for k, v := range got {
		out[k] = v
	}
	for _, k := range keys {
		if _, ok := u.keys[k]; ok {
			out[k] = true
		}
	}
	return out, nil
}

// Mark guarda as chaves mandadas. Quando o banco falha, ficam na memória, e o erro volta para o log.
func (u *Unsaved) Mark(ctx context.Context, st Sent, keys []string, at time.Time) error {
	err := st.MarkNotificationsSent(ctx, keys, at)
	if err != nil {
		for _, k := range keys {
			u.Remember(k, at)
		}
	}
	return err
}

// Remember guarda uma chave só na memória; Has diz se ela está lá; Forget a tira.
func (u *Unsaved) Remember(key string, at time.Time) {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.keys == nil {
		u.keys = map[string]time.Time{}
	}
	if len(u.keys) < maxUnsaved {
		u.keys[key] = at
	}
}

func (u *Unsaved) Has(key string) bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	_, ok := u.keys[key]
	return ok
}

func (u *Unsaved) Forget(key string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	delete(u.keys, key)
}

// flush tenta guardar o que ficou na memória. A falha não é novidade: espera a próxima passada.
func (u *Unsaved) flush(ctx context.Context, st Sent) {
	u.mu.Lock()
	byTime := map[time.Time][]string{}
	for k, at := range u.keys {
		byTime[at] = append(byTime[at], k)
	}
	u.mu.Unlock()
	for at, ks := range byTime {
		if st.MarkNotificationsSent(ctx, ks, at) != nil {
			return
		}
		for _, k := range ks {
			u.Forget(k)
		}
	}
}
