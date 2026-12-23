package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/texto"
)

// MacSupportPassword é a senha que a conta de suporte tem hoje em todos os Macs (migração 0138, docs/admin-local.md).
type MacSupportPassword struct {
	Account     string
	Escrow      []byte // o envelope (adminpw.SealShared)
	EscrowKeyID string
	SetAt       time.Time
	SetBy       string
}

// MacSupportPassword: a da conta. ok falso: ninguém a guardou.
func (p *Postgres) MacSupportPassword(ctx context.Context, account string) (m MacSupportPassword, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `SELECT account, escrow, escrow_key_id, set_at, set_by FROM mac_support_passwords WHERE account = $1`, account).
		Scan(&m.Account, &m.Escrow, &m.EscrowKeyID, &m.SetAt, &m.SetBy)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, false, nil
	}
	m.SetAt = m.SetAt.UTC()
	return m, err == nil, err
}

// SetMacSupportPassword guarda, ou troca, a da conta.
func (p *Postgres) SetMacSupportPassword(ctx context.Context, m MacSupportPassword) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO mac_support_passwords (account, escrow, escrow_key_id, set_at, set_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (account) DO UPDATE SET escrow = EXCLUDED.escrow, escrow_key_id = EXCLUDED.escrow_key_id, set_at = EXCLUDED.set_at, set_by = EXCLUDED.set_by`,
		m.Account, m.Escrow, m.EscrowKeyID, m.SetAt, texto.Clean(m.SetBy))
	return err
}

// DeleteMacSupportPassword apaga a da conta. Falso: não havia.
func (p *Postgres) DeleteMacSupportPassword(ctx context.Context, account string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM mac_support_passwords WHERE account = $1`, account)
	return tag.RowsAffected() > 0, err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) MacSupportPassword(_ context.Context, account string) (MacSupportPassword, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	x, ok := m.macSupport[account]
	x.Escrow = slices.Clone(x.Escrow)
	return x, ok, nil
}

func (m *Memory) SetMacSupportPassword(_ context.Context, x MacSupportPassword) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.macSupport == nil {
		m.macSupport = map[string]MacSupportPassword{}
	}
	x.Escrow, x.SetAt, x.SetBy = slices.Clone(x.Escrow), x.SetAt.UTC(), texto.Clean(x.SetBy)
	m.macSupport[x.Account] = x
	return nil
}

func (m *Memory) DeleteMacSupportPassword(_ context.Context, account string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.macSupport[account]
	delete(m.macSupport, account)
	return ok, nil
}
