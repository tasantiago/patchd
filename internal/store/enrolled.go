package store

import (
	"context"
	"time"
)

// EnrolledAt: quando cada computador se registrou. O que entrou por outro caminho (a Apple) conta de quando apareceu.
func (p *Postgres) EnrolledAt(ctx context.Context, ids []string) (map[string]time.Time, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, coalesce(enrolled_at, first_seen_at) FROM machines WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]time.Time, len(ids))
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return nil, err
		}
		out[id] = at.UTC()
	}
	return out, rows.Err()
}

// EnrolledAt na memória.
func (m *Memory) EnrolledAt(_ context.Context, ids []string) (map[string]time.Time, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]time.Time, len(ids))
	for _, id := range ids {
		if mm := m.machines[id]; mm != nil {
			out[id] = mm.firstSeenAt.UTC()
		}
	}
	return out, nil
}
