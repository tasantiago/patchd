package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/texto"
)

// UserNotice é um aviso da TI para quem usa os computadores (migração 0112, docs/avisos.md).
type UserNotice struct {
	ID        int64
	Text      string
	Level     string // protocol.NoticeInfo ou NoticeWarn
	Building  string // o prédio do patrimônio, exato; vazio: todos
	CreatedAt time.Time
	CreatedBy string
	Until     time.Time
	EndedAt   *time.Time
	EndedBy   string
}

// Active: o aviso vale agora.
func (n UserNotice) Active(now time.Time) bool { return n.EndedAt == nil && now.Before(n.Until) }

const noticeCols = `id, body, level, building, created_at, created_by, until_at, ended_at, ended_by`

func scanUserNotice(r pgx.CollectableRow) (n UserNotice, err error) {
	err = r.Scan(&n.ID, &n.Text, &n.Level, &n.Building, &n.CreatedAt, &n.CreatedBy, &n.Until, &n.EndedAt, &n.EndedBy)
	n.CreatedAt, n.Until, n.EndedAt = n.CreatedAt.UTC(), n.Until.UTC(), utc(n.EndedAt)
	return n, err
}

// AddUserNotice publica o aviso.
func (p *Postgres) AddUserNotice(ctx context.Context, n UserNotice) (id int64, err error) {
	texto.CleanAll(&n)
	err = p.pool.QueryRow(ctx, `INSERT INTO user_notices (body, level, building, created_at, created_by, until_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		n.Text, n.Level, n.Building, n.CreatedAt, n.CreatedBy, n.Until).Scan(&id)
	return id, err
}

// ActiveUserNotices: os que valem em now, do mais novo para o mais antigo.
func (p *Postgres) ActiveUserNotices(ctx context.Context, now time.Time) ([]UserNotice, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+noticeCols+` FROM user_notices WHERE ended_at IS NULL AND until_at > $1 ORDER BY id DESC LIMIT 100`, now)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanUserNotice)
}

// UserNotices: os últimos, valendo ou não, do mais novo para o mais antigo.
func (p *Postgres) UserNotices(ctx context.Context, limit int) ([]UserNotice, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+noticeCols+` FROM user_notices ORDER BY id DESC LIMIT $1`, limitOr(limit, 50))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanUserNotice)
}

// EndUserNotice encerra o aviso antes da hora. ok: ele ainda valia.
func (p *Postgres) EndUserNotice(ctx context.Context, id int64, by string, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE user_notices SET ended_at = $3, ended_by = $2 WHERE id = $1 AND ended_at IS NULL AND until_at > $3`, id, texto.Clean(by), at)
	return t.RowsAffected() > 0, err
}

func (m *Memory) AddUserNotice(_ context.Context, n UserNotice) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&n)
	n.ID, n.CreatedAt, n.Until = int64(len(m.userNotices)+1), n.CreatedAt.UTC(), n.Until.UTC()
	m.userNotices = append(m.userNotices, n)
	return n.ID, nil
}

func (m *Memory) ActiveUserNotices(ctx context.Context, now time.Time) ([]UserNotice, error) {
	l, err := m.UserNotices(ctx, 1<<20)
	return slices.DeleteFunc(l, func(n UserNotice) bool { return !n.Active(now) }), err
}

func (m *Memory) UserNotices(_ context.Context, limit int) ([]UserNotice, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.userNotices)
	slices.Reverse(out)
	return out[:min(len(out), limitOr(limit, 50))], nil
}

func (m *Memory) EndUserNotice(_ context.Context, id int64, by string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.userNotices)) || !m.userNotices[id-1].Active(at) {
		return false, nil
	}
	at = at.UTC()
	m.userNotices[id-1].EndedAt, m.userNotices[id-1].EndedBy = &at, texto.Clean(by)
	return true, nil
}
