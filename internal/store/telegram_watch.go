package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// TelegramJobWatch: um job pedido pelo robô do Telegram esperando o resultado (migração 0102).
type TelegramJobWatch struct {
	JobID      int64
	MachineID  string
	TelegramID int64
	CreatedAt  time.Time
}

// WatchTelegramJob guarda o job para o robô avisar o resultado. O mesmo job duas vezes: fica
// o primeiro.
func (p *Postgres) WatchTelegramJob(ctx context.Context, w TelegramJobWatch) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO telegram_job_watch (job_id, machine_id, telegram_id, created_at)
		VALUES ($1, $2, $3, $4) ON CONFLICT (job_id) DO NOTHING`, w.JobID, w.MachineID, w.TelegramID, w.CreatedAt)
	return err
}

// TelegramJobWatches: os jobs esperando, os mais antigos primeiro (até limit).
func (p *Postgres) TelegramJobWatches(ctx context.Context, limit int) ([]TelegramJobWatch, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT job_id, machine_id, telegram_id, created_at FROM telegram_job_watch
		ORDER BY created_at, job_id LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramJobWatch, error) {
		var w TelegramJobWatch
		err := r.Scan(&w.JobID, &w.MachineID, &w.TelegramID, &w.CreatedAt)
		w.CreatedAt = w.CreatedAt.UTC()
		return w, err
	})
}

// DeleteTelegramJobWatch: o resultado foi mandado (ou não há mais a quem mandar).
func (p *Postgres) DeleteTelegramJobWatch(ctx context.Context, jobID int64) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM telegram_job_watch WHERE job_id = $1`, jobID)
	return err
}

// --- Memória -----------------------------------------------------------------------------

func (m *Memory) WatchTelegramJob(_ context.Context, w TelegramJobWatch) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.tgWatches == nil {
		m.tgWatches = map[int64]TelegramJobWatch{}
	}
	if _, ok := m.tgWatches[w.JobID]; !ok {
		w.CreatedAt = w.CreatedAt.UTC()
		m.tgWatches[w.JobID] = w
	}
	return nil
}

func (m *Memory) TelegramJobWatches(_ context.Context, limit int) ([]TelegramJobWatch, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []TelegramJobWatch
	for _, w := range m.tgWatches {
		out = append(out, w)
	}
	slices.SortFunc(out, func(a, b TelegramJobWatch) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.JobID, b.JobID))
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (m *Memory) DeleteTelegramJobWatch(_ context.Context, jobID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tgWatches, jobID)
	return nil
}
