package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// BIOSMinimum é a versão mínima da BIOS que a casa exige de um modelo (docs/bios-versoes.md).
type BIOSMinimum struct {
	Model, Name string // a chave e o nome, de biosver.Model
	Version     string
	Released    time.Time // zero: a placa não informou
	SetBy       string
	SetAt       time.Time
}

var errBIOSMinimum = errors.New("a versão mínima precisa do modelo e da versão")

// BIOSMinimums lista as mínimas, pela chave do modelo.
func (p *Postgres) BIOSMinimums(ctx context.Context) ([]BIOSMinimum, error) {
	rows, err := p.pool.Query(ctx, `SELECT model, name, version, released, set_by, set_at FROM bios_minimums ORDER BY model COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BIOSMinimum, error) {
		var m BIOSMinimum
		var released *time.Time
		err := r.Scan(&m.Model, &m.Name, &m.Version, &released, &m.SetBy, &m.SetAt)
		if released != nil {
			m.Released = released.UTC()
		}
		return m, err
	})
}

// SetBIOSMinimum grava (ou troca) a mínima de um modelo.
func (p *Postgres) SetBIOSMinimum(ctx context.Context, m BIOSMinimum) error {
	if m.Model == "" || m.Version == "" {
		return errBIOSMinimum
	}
	var released *time.Time
	if !m.Released.IsZero() {
		released = &m.Released
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO bios_minimums (model, name, version, released, set_by, set_at) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (model) DO UPDATE SET name = excluded.name, version = excluded.version, released = excluded.released, set_by = excluded.set_by, set_at = excluded.set_at`,
		m.Model, m.Name, m.Version, released, m.SetBy, m.SetAt)
	return err
}

// DeleteBIOSMinimum tira a exigência de um modelo.
func (p *Postgres) DeleteBIOSMinimum(ctx context.Context, model string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM bios_minimums WHERE model = $1`, model)
	return tag.RowsAffected() > 0, err
}

// BIOSMinimums na memória.
func (m *Memory) BIOSMinimums(context.Context) ([]BIOSMinimum, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]BIOSMinimum, 0, len(m.biosMinimums))
	for _, x := range m.biosMinimums {
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b BIOSMinimum) int { return strings.Compare(a.Model, b.Model) })
	return out, nil
}

// SetBIOSMinimum na memória.
func (m *Memory) SetBIOSMinimum(_ context.Context, x BIOSMinimum) error {
	if x.Model == "" || x.Version == "" {
		return errBIOSMinimum
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.biosMinimums == nil {
		m.biosMinimums = map[string]BIOSMinimum{}
	}
	m.biosMinimums[x.Model] = x
	return nil
}

// DeleteBIOSMinimum na memória.
func (m *Memory) DeleteBIOSMinimum(_ context.Context, model string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.biosMinimums[model]
	delete(m.biosMinimums, model)
	return ok, nil
}

// InheritBIOSPassword guarda, já ativa, a senha da BIOS que veio do registro anterior do mesmo computador (docs/bios-senha.md, seção 13). false: este registro já
// tem uma em uso, pendente ou incerta, e ela não é tocada.
func (p *Postgres) InheritBIOSPassword(ctx context.Context, b BIOSPassword) (BIOSPassword, bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return BIOSPassword{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	b, ok, err := insertActiveBIOS(ctx, tx, b)
	if err != nil || !ok {
		return BIOSPassword{}, false, err
	}
	return b, true, tx.Commit(ctx)
}

// insertActiveBIOS guarda uma senha que já está na BIOS. false: o computador já tem uma em uso, pendente ou incerta.
func insertActiveBIOS(ctx context.Context, tx pgx.Tx, b BIOSPassword) (BIOSPassword, bool, error) {
	var busy bool
	err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM bios_passwords WHERE machine_id = m.id AND state IN ('ativa', 'pendente', 'incerta'))
		FROM machines m WHERE m.id = $1 AND m.retired_at IS NULL FOR UPDATE`, b.MachineID).Scan(&busy)
	if errors.Is(err, pgx.ErrNoRows) {
		return BIOSPassword{}, false, ErrNoMachine
	}
	if err != nil || busy {
		return BIOSPassword{}, false, err
	}
	b.State, b.UpdatedAt, b.Reveals, b.LastRevealedAt, b.LastRevealedBy, b.JobID = BIOSActive, b.CreatedAt, 0, nil, "", 0
	err = tx.QueryRow(ctx, `
		INSERT INTO bios_passwords (machine_id, state, escrow, escrow_key_id, created_at, created_by, updated_at, result)
		VALUES ($1, $2, $3, $4, $5, $6, $5, $7) RETURNING id`,
		b.MachineID, b.State, b.Escrow, b.EscrowKeyID, b.CreatedAt, b.CreatedBy, b.Result).Scan(&b.ID)
	return b, err == nil, err
}

// InheritBIOSPassword na memória.
func (m *Memory) InheritBIOSPassword(_ context.Context, b BIOSPassword) (BIOSPassword, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.insertActiveBIOS(b)
}

func (m *Memory) insertActiveBIOS(b BIOSPassword) (BIOSPassword, bool, error) {
	if mm := m.machines[b.MachineID]; mm == nil || !mm.retiredAt.IsZero() {
		return BIOSPassword{}, false, ErrNoMachine
	}
	for _, c := range m.biosPasswords {
		if c.MachineID == b.MachineID && (c.State == BIOSActive || c.State == BIOSPending || c.State == BIOSUncertain) {
			return BIOSPassword{}, false, nil
		}
	}
	b.ID = int64(len(m.biosPasswords) + 1)
	b.State, b.UpdatedAt, b.Reveals, b.LastRevealedAt, b.LastRevealedBy, b.JobID = BIOSActive, b.CreatedAt, 0, nil, "", 0
	b.Escrow = slices.Clone(b.Escrow)
	m.biosPasswords = append(m.biosPasswords, b)
	return cloneBIOS(b), true, nil
}
