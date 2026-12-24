package store

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// TelegramPost: uma mensagem do canal com o botão Aprovar, que o robô atualiza com quem decidiu (docs/telegram.md).
type TelegramPost struct {
	ChatID, MessageID   int64
	Kind                string
	PostedAt, UpdatedAt time.Time
	Items               json.RawMessage // o que cada Kind precisa para refazer a mensagem
}

// maxTelegramPosts: as mais novas; as outras continuam como estão no canal.
const maxTelegramPosts = 50

// SaveTelegramPost guarda a mensagem, ou a muda.
func (p *Postgres) SaveTelegramPost(ctx context.Context, t TelegramPost) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO telegram_posts (chat_id, message_id, kind, posted_at, updated_at, items) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (chat_id, message_id) DO UPDATE SET updated_at = excluded.updated_at, items = excluded.items`,
		t.ChatID, t.MessageID, t.Kind, t.PostedAt, t.UpdatedAt, t.items())
	return err
}

func (t TelegramPost) items() json.RawMessage {
	if len(t.Items) == 0 {
		return json.RawMessage("[]")
	}
	return t.Items
}

// TelegramPosts: as mensagens guardadas, da mais nova para a mais antiga.
func (p *Postgres) TelegramPosts(ctx context.Context) ([]TelegramPost, error) {
	rows, err := p.pool.Query(ctx, `SELECT chat_id, message_id, kind, posted_at, updated_at, items FROM telegram_posts ORDER BY posted_at DESC, message_id DESC LIMIT $1`, maxTelegramPosts)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramPost, error) {
		var t TelegramPost
		err := r.Scan(&t.ChatID, &t.MessageID, &t.Kind, &t.PostedAt, &t.UpdatedAt, &t.Items)
		t.PostedAt, t.UpdatedAt = t.PostedAt.UTC(), t.UpdatedAt.UTC()
		return t, err
	})
}

// DeleteTelegramPost esquece a mensagem. Ela continua no canal.
func (p *Postgres) DeleteTelegramPost(ctx context.Context, chatID, messageID int64) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM telegram_posts WHERE chat_id = $1 AND message_id = $2`, chatID, messageID)
	return err
}

// SaveTelegramPost na memória.
func (m *Memory) SaveTelegramPost(ctx context.Context, t TelegramPost) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tgPosts == nil {
		m.tgPosts = map[[2]int64]TelegramPost{}
	}
	k := [2]int64{t.ChatID, t.MessageID}
	if old, ok := m.tgPosts[k]; ok {
		t.Kind, t.PostedAt = old.Kind, old.PostedAt
	}
	t.Items = slices.Clone(t.items())
	m.tgPosts[k] = t
	return nil
}

// TelegramPosts na memória.
func (m *Memory) TelegramPosts(ctx context.Context) ([]TelegramPost, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]TelegramPost, 0, len(m.tgPosts))
	for _, t := range m.tgPosts {
		t.Items = slices.Clone(t.Items)
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b TelegramPost) int {
		return cmp.Or(b.PostedAt.Compare(a.PostedAt), cmp.Compare(b.MessageID, a.MessageID))
	})
	return out[:min(len(out), maxTelegramPosts)], nil
}

// DeleteTelegramPost na memória.
func (m *Memory) DeleteTelegramPost(ctx context.Context, chatID, messageID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tgPosts, [2]int64{chatID, messageID})
	return nil
}
