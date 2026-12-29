package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/bioschange"
	"github.com/tasantiago/patchd/internal/texto"
)

// BIOSChange é uma mudança na BIOS de um computador (migração 0162, docs/bios-mudancas.md).
type BIOSChange struct {
	ID        int64
	MachineID string
	At        time.Time // quando chegou o inventário que a mostrou
	bioschange.Change
}

// BIOSChangeFilter: MachineID vazio, todos os do parque; Since zero, desde sempre.
type BIOSChangeFilter struct {
	MachineID string
	Since     time.Time
	Cause     string
	Weaker    bool // só as que abriram uma porta
	Limit     int
}

// AddBIOSChanges guarda as mudanças que um inventário mostrou.
func (p *Postgres) AddBIOSChanges(ctx context.Context, machineID string, at time.Time, changes []bioschange.Change) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, c := range changes {
		var job *int64
		if c.Job != 0 {
			job = &c.Job
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO bios_changes (machine_id, at, name, from_value, to_value, weaker, cause, job_id) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
			machineID, at, texto.Clean(c.Name), texto.Clean(c.From), texto.Clean(c.To), c.Weaker, c.Cause, job); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `DELETE FROM bios_changes WHERE machine_id = $1 AND at < $2`, machineID, at.Add(-keepPostureEvents)); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// BIOSChanges lista as mudanças, da mais nova para a mais velha. Sem MachineID, as aposentadas ficam de fora.
func (p *Postgres) BIOSChanges(ctx context.Context, f BIOSChangeFilter) ([]BIOSChange, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT c.id, c.machine_id, c.at, c.name, c.from_value, c.to_value, c.weaker, c.cause, coalesce(c.job_id, 0)
		FROM bios_changes c JOIN machines m ON m.id = c.machine_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR c.machine_id = $1) AND c.at >= $2 AND ($3 = '' OR c.cause = $3) AND (c.weaker OR NOT $4)
		ORDER BY c.id DESC LIMIT $5`, f.MachineID, f.Since, f.Cause, f.Weaker, limitOr(f.Limit, 100))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (BIOSChange, error) {
		var c BIOSChange
		err := r.Scan(&c.ID, &c.MachineID, &c.At, &c.Name, &c.From, &c.To, &c.Weaker, &c.Cause, &c.Job)
		c.At = c.At.UTC()
		return c, err
	})
}

// AddBIOSChanges na memória.
func (m *Memory) AddBIOSChanges(_ context.Context, machineID string, at time.Time, changes []bioschange.Change) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range changes {
		m.biosChanges = append(m.biosChanges, BIOSChange{ID: int64(len(m.biosChanges) + 1), MachineID: machineID, At: at.UTC(), Change: c})
	}
	return nil
}

// BIOSChanges na memória.
func (m *Memory) BIOSChanges(_ context.Context, f BIOSChangeFilter) ([]BIOSChange, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []BIOSChange{}
	for _, c := range slices.Backward(m.biosChanges) {
		mm := m.machines[c.MachineID]
		if f.MachineID != "" && c.MachineID != f.MachineID || f.MachineID == "" && (mm == nil || !mm.retiredAt.IsZero()) || c.At.Before(f.Since) ||
			f.Cause != "" && c.Cause != f.Cause || f.Weaker && !c.Weaker || len(out) == limitOr(f.Limit, 100) {
			continue
		}
		out = append(out, c)
	}
	return out, nil
}
