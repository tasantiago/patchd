package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// TelegramReturnWatch: quem quer saber quando a máquina voltar (migração 0109).
type TelegramReturnWatch struct {
	MachineID  string
	TelegramID int64
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastSeen   time.Time // o último contato da máquina (só na leitura); zero: nunca
}

// WatchReturn guarda (ou renova) o pedido. ok: a máquina existe.
func (p *Postgres) WatchReturn(ctx context.Context, w TelegramReturnWatch) (bool, error) {
	t, err := p.pool.Exec(ctx, `
		INSERT INTO telegram_return_watch (machine_id, telegram_id, created_at, expires_at) SELECT id, $2, $3, $4 FROM machines WHERE id = $1 AND retired_at IS NULL
		ON CONFLICT (machine_id, telegram_id) DO UPDATE SET created_at = $3, expires_at = $4`, w.MachineID, w.TelegramID, w.CreatedAt, w.ExpiresAt)
	return t.RowsAffected() > 0, err
}

// ReturnWatches: os pedidos, do mais antigo para o mais novo.
func (p *Postgres) ReturnWatches(ctx context.Context) ([]TelegramReturnWatch, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT w.machine_id, w.telegram_id, w.created_at, w.expires_at, coalesce(m.last_seen_at, 'epoch') FROM telegram_return_watch w JOIN machines m ON m.id = w.machine_id
		ORDER BY w.created_at, w.machine_id, w.telegram_id LIMIT 1000`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (w TelegramReturnWatch, err error) {
		err = r.Scan(&w.MachineID, &w.TelegramID, &w.CreatedAt, &w.ExpiresAt, &w.LastSeen)
		w.CreatedAt, w.ExpiresAt, w.LastSeen = w.CreatedAt.UTC(), w.ExpiresAt.UTC(), w.LastSeen.UTC()
		return w, err
	})
}

// UnwatchReturn tira o pedido (avisado, vencido ou desistido).
func (p *Postgres) UnwatchReturn(ctx context.Context, machineID string, telegramID int64) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM telegram_return_watch WHERE machine_id = $1 AND telegram_id = $2`, machineID, telegramID)
	return err
}

func (m *Memory) returnIndex(machineID string, telegramID int64) int {
	return slices.IndexFunc(m.tgReturns, func(o TelegramReturnWatch) bool { return o.MachineID == machineID && o.TelegramID == telegramID })
}

func (m *Memory) WatchReturn(_ context.Context, w TelegramReturnWatch) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if mm := m.machines[w.MachineID]; mm == nil || !mm.retiredAt.IsZero() {
		return false, nil
	}
	w.CreatedAt, w.ExpiresAt = w.CreatedAt.UTC(), w.ExpiresAt.UTC()
	if i := m.returnIndex(w.MachineID, w.TelegramID); i >= 0 {
		m.tgReturns[i] = w
		return true, nil
	}
	m.tgReturns = append(m.tgReturns, w)
	return true, nil
}

func (m *Memory) ReturnWatches(context.Context) ([]TelegramReturnWatch, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.tgReturns)
	for i := range out {
		if mm := m.machines[out[i].MachineID]; mm != nil {
			out[i].LastSeen = mm.lastSeenAt.UTC()
		}
	}
	slices.SortStableFunc(out, func(a, b TelegramReturnWatch) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.MachineID, b.MachineID))
	})
	return out, nil
}

func (m *Memory) UnwatchReturn(_ context.Context, machineID string, telegramID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i := m.returnIndex(machineID, telegramID); i >= 0 {
		m.tgReturns = slices.Delete(m.tgReturns, i, i+1)
	}
	return nil
}
