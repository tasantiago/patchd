package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

const (
	// RecoveryRetention: por quanto tempo fica guardado que o agente parou.
	RecoveryRetention = 180 * 24 * time.Hour
	// maxRecoveries: por computador. Um relógio que anda para trás e para a frente faria cada ocorrência parecer nova.
	maxRecoveries = 200
)

// Recovery é uma vez em que o agente de um computador deixou de funcionar (docs/recuperacao.md).
type Recovery struct {
	MachineID, Hostname, AgentVersion string
	LastSeenAt                        time.Time // a última vez que o agente, e não a recuperação, falou
	ReportedAt                        time.Time
	protocol.RecoveryIncident
}

// RecoveryFilter: MachineID vazio, os computadores em uso.
type RecoveryFilter struct {
	MachineID string
	Since     time.Time
	Limit     int
}

// SaveRecoveries guarda o que a recuperação contou. A mesma ocorrência, contada de novo, é atualizada; a que já acabou não volta a ficar em aberto.
func (p *Postgres) SaveRecoveries(ctx context.Context, machineID string, l []protocol.RecoveryIncident, now time.Time) error {
	b := &pgx.Batch{}
	for _, i := range l {
		texto.CleanAll(&i)
		b.Queue(`
			INSERT INTO agent_recoveries (machine_id, since, problem, tries, fixed_at, ours, why, failure, reported_at) VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
			ON CONFLICT (machine_id, since) DO UPDATE SET problem = excluded.problem, tries = excluded.tries, fixed_at = excluded.fixed_at, ours = excluded.ours,
				why = excluded.why, failure = excluded.failure, reported_at = excluded.reported_at
			WHERE agent_recoveries.fixed_at IS NULL`, machineID, i.Since, i.Problem, i.Tries, i.FixedAt, i.Ours, i.Why, i.Failure, now)
	}
	b.Queue(`DELETE FROM agent_recoveries WHERE machine_id = $1 AND since NOT IN (SELECT since FROM agent_recoveries WHERE machine_id = $1 ORDER BY since DESC LIMIT $2)`, machineID, maxRecoveries)
	return p.pool.SendBatch(ctx, b).Close()
}

// Recoveries: da mais recente para a mais antiga.
func (p *Postgres) Recoveries(ctx context.Context, f RecoveryFilter) ([]Recovery, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT r.machine_id, coalesce(i.hostname, ''), coalesce(m.agent_version, ''), m.last_seen_at, r.reported_at, r.since, r.problem, r.tries, r.fixed_at, r.ours, r.why, r.failure
		FROM agent_recoveries r JOIN machines m ON m.id = r.machine_id LEFT JOIN inventory_reports i ON i.id = m.current_inventory_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR r.machine_id = $1) AND r.since >= $2
		ORDER BY r.since DESC, r.machine_id LIMIT $3`, f.MachineID, f.Since, limitOr(f.Limit, 5000))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (r Recovery, err error) {
		err = row.Scan(&r.MachineID, &r.Hostname, &r.AgentVersion, &r.LastSeenAt, &r.ReportedAt, &r.Since, &r.Problem, &r.Tries, &r.FixedAt, &r.Ours, &r.Why, &r.Failure)
		r.LastSeenAt, r.ReportedAt, r.Since = r.LastSeenAt.UTC(), r.ReportedAt.UTC(), r.Since.UTC()
		if r.FixedAt != nil {
			at := r.FixedAt.UTC()
			r.FixedAt = &at
		}
		return r, err
	})
}

// mergeRecoveries: na mescla, o histórico segue com o equipamento.
func mergeRecoveries(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO agent_recoveries (machine_id, since, problem, tries, fixed_at, ours, why, failure, reported_at)
		SELECT $2, since, problem, tries, fixed_at, ours, why, failure, reported_at FROM agent_recoveries WHERE machine_id = $1
		ON CONFLICT (machine_id, since) DO NOTHING`, source, target); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM agent_recoveries WHERE machine_id = $1`, source)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) SaveRecoveries(_ context.Context, machineID string, l []protocol.RecoveryIncident, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, i := range l {
		texto.CleanAll(&i)
		m.saveRecovery(Recovery{MachineID: machineID, ReportedAt: now, RecoveryIncident: i})
	}
	slices.SortFunc(m.recoveries, newestRecovery)
	n := 0
	m.recoveries = slices.DeleteFunc(m.recoveries, func(r Recovery) bool {
		if r.MachineID == machineID {
			n++
		}
		return r.MachineID == machineID && n > maxRecoveries
	})
	return nil
}

func (m *Memory) saveRecovery(r Recovery) {
	i := slices.IndexFunc(m.recoveries, func(o Recovery) bool { return o.MachineID == r.MachineID && o.Since.Equal(r.Since) })
	switch {
	case i < 0:
		m.recoveries = append(m.recoveries, r)
	case m.recoveries[i].FixedAt == nil:
		m.recoveries[i] = r
	}
}

func newestRecovery(x, y Recovery) int {
	return cmp.Or(y.Since.Compare(x.Since), cmp.Compare(x.MachineID, y.MachineID))
}

func (m *Memory) Recoveries(_ context.Context, f RecoveryFilter) ([]Recovery, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []Recovery{}
	for _, r := range m.recoveries {
		mm := m.machines[r.MachineID]
		if mm == nil || f.MachineID == "" && !mm.retiredAt.IsZero() || f.MachineID != "" && r.MachineID != f.MachineID || r.Since.Before(f.Since) {
			continue
		}
		r.AgentVersion, r.LastSeenAt = mm.agentVersion, mm.lastSeenAt
		if mm.inventory != nil {
			r.Hostname = mm.inventory.OS.Hostname
		}
		out = append(out, r)
	}
	slices.SortFunc(out, newestRecovery)
	return out[:min(len(out), limitOr(f.Limit, 5000))], nil
}

func (m *Memory) mergeRecoveries(source, target string) {
	old := m.recoveries
	m.recoveries = nil
	for _, r := range old {
		if r.MachineID == target {
			m.saveRecovery(r)
		}
	}
	for _, r := range old {
		if r.MachineID == target {
			continue
		}
		if r.MachineID == source {
			if r.MachineID = target; slices.ContainsFunc(m.recoveries, func(o Recovery) bool { return o.MachineID == target && o.Since.Equal(r.Since) }) {
				continue
			}
		}
		m.recoveries = append(m.recoveries, r)
	}
}
