package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// PanelFactor é o segundo fator de uma conta do painel (migração 0124, docs/segundo-fator.md).
type PanelFactor struct {
	Source, Username string
	Secret           []byte   // cifrado; só o servidor abre
	Codes            []string // o hash de cada código de reserva que ainda vale
	EnabledAt        time.Time
	LastStep         int64 // o último passo do autenticador aceito: o mesmo código não vale duas vezes
	UsedAt           *time.Time
}

const factorColumns = `source, username, secret, codes, enabled_at, last_step, used_at`

func scanFactor(r pgx.CollectableRow) (f PanelFactor, err error) {
	err = r.Scan(&f.Source, &f.Username, &f.Secret, &f.Codes, &f.EnabledAt, &f.LastStep, &f.UsedAt)
	f.EnabledAt, f.UsedAt = f.EnabledAt.UTC(), utc(f.UsedAt)
	return f, err
}

// PanelFactor lê o da conta.
func (p *Postgres) PanelFactor(ctx context.Context, source, username string) (PanelFactor, bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+factorColumns+` FROM panel_factors WHERE source = $1 AND username = $2`, source, username)
	if err != nil {
		return PanelFactor{}, false, err
	}
	f, err := pgx.CollectOneRow(rows, scanFactor)
	if errors.Is(err, pgx.ErrNoRows) {
		return PanelFactor{}, false, nil
	}
	return f, err == nil, err
}

// PanelFactors: todos, em ordem de nome.
func (p *Postgres) PanelFactors(ctx context.Context) ([]PanelFactor, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+factorColumns+` FROM panel_factors ORDER BY username, source`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanFactor)
}

// SavePanelFactor cadastra, ou troca, o segundo fator da conta.
func (p *Postgres) SavePanelFactor(ctx context.Context, f PanelFactor) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO panel_factors (source, username, secret, codes, enabled_at, last_step) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (source, username) DO UPDATE SET secret = $3, codes = $4, enabled_at = $5, last_step = $6, used_at = NULL`,
		f.Source, f.Username, f.Secret, append([]string{}, f.Codes...), f.EnabledAt, f.LastStep)
	return err
}

// SetPanelFactorCodes troca os códigos de reserva.
func (p *Postgres) SetPanelFactorCodes(ctx context.Context, source, username string, codes []string) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE panel_factors SET codes = $3 WHERE source = $1 AND username = $2`, source, username, append([]string{}, codes...))
	return t.RowsAffected() > 0, err
}

// UsePanelFactorStep gasta um passo do autenticador. false: já foi usado (ou um mais novo).
func (p *Postgres) UsePanelFactorStep(ctx context.Context, source, username string, step int64, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE panel_factors SET last_step = $3, used_at = $4 WHERE source = $1 AND username = $2 AND last_step < $3`, source, username, step, at)
	return t.RowsAffected() > 0, err
}

// UsePanelFactorCode gasta um código de reserva. left: quantos ainda valem.
func (p *Postgres) UsePanelFactorCode(ctx context.Context, source, username, hash string, at time.Time) (left int, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `UPDATE panel_factors SET codes = array_remove(codes, $3), used_at = $4 WHERE source = $1 AND username = $2 AND $3 = ANY(codes)
		RETURNING cardinality(codes)`, source, username, hash, at).Scan(&left)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return left, err == nil, err
}

// DeletePanelFactor tira o segundo fator da conta.
func (p *Postgres) DeletePanelFactor(ctx context.Context, source, username string) (bool, error) {
	t, err := p.pool.Exec(ctx, `DELETE FROM panel_factors WHERE source = $1 AND username = $2`, source, username)
	return t.RowsAffected() > 0, err
}

// --- Memória --------------------------------------------------------------------------------

func factorKey(source, username string) string { return source + "\x00" + username }

func cloneFactor(f PanelFactor) PanelFactor {
	f.Secret, f.Codes = slices.Clone(f.Secret), slices.Clone(f.Codes)
	return f
}

func (m *Memory) PanelFactor(_ context.Context, source, username string) (PanelFactor, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	f, ok := m.factors[factorKey(source, username)]
	return cloneFactor(f), ok, nil
}

func (m *Memory) PanelFactors(context.Context) ([]PanelFactor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []PanelFactor{}
	for _, f := range m.factors {
		out = append(out, cloneFactor(f))
	}
	slices.SortFunc(out, func(a, b PanelFactor) int {
		return strings.Compare(a.Username+"\x00"+a.Source, b.Username+"\x00"+b.Source)
	})
	return out, nil
}

func (m *Memory) SavePanelFactor(_ context.Context, f PanelFactor) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.factors == nil {
		m.factors = map[string]PanelFactor{}
	}
	f.EnabledAt, f.UsedAt = f.EnabledAt.UTC(), nil
	m.factors[factorKey(f.Source, f.Username)] = cloneFactor(f)
	return nil
}

// changeFactor muda o da conta, com a trava. change devolve false para não mudar nada.
func (m *Memory) changeFactor(source, username string, change func(f *PanelFactor) bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	f, ok := m.factors[factorKey(source, username)]
	if f = cloneFactor(f); !ok || !change(&f) {
		return false
	}
	m.factors[factorKey(source, username)] = f
	return true
}

func (m *Memory) SetPanelFactorCodes(_ context.Context, source, username string, codes []string) (bool, error) {
	return m.changeFactor(source, username, func(f *PanelFactor) bool { f.Codes = slices.Clone(codes); return true }), nil
}

func (m *Memory) UsePanelFactorStep(_ context.Context, source, username string, step int64, at time.Time) (bool, error) {
	return m.changeFactor(source, username, func(f *PanelFactor) bool {
		if f.LastStep >= step {
			return false
		}
		at = at.UTC()
		f.LastStep, f.UsedAt = step, &at
		return true
	}), nil
}

func (m *Memory) UsePanelFactorCode(_ context.Context, source, username, hash string, at time.Time) (left int, ok bool, err error) {
	ok = m.changeFactor(source, username, func(f *PanelFactor) bool {
		i := slices.Index(f.Codes, hash)
		if i < 0 {
			return false
		}
		at = at.UTC()
		f.Codes, f.UsedAt = slices.Delete(f.Codes, i, i+1), &at
		left = len(f.Codes)
		return true
	})
	return left, ok, nil
}

func (m *Memory) DeletePanelFactor(_ context.Context, source, username string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.factors[factorKey(source, username)]
	delete(m.factors, factorKey(source, username))
	return ok, nil
}
