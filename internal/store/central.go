package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
)

// CentralGone é um computador de que o arquivo da Central sumiu (docs/antivirus.md), pelo último estado que ele mandou.
type CentralGone struct {
	MachineID, Hostname, AgentVersion string
	LastSeenAt                        time.Time
	protocol.CentralGone
}

// CentralsGone lista os computadores da frota de que a Central sumiu, do mais recente para o mais antigo.
func (p *Postgres) CentralsGone(ctx context.Context) ([]CentralGone, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, coalesce(i.hostname, ''), coalesce(m.agent_version, ''), m.last_seen_at, m.state->'central'
		FROM machines m LEFT JOIN inventory_reports i ON i.id = m.current_inventory_id
		WHERE m.retired_at IS NULL AND m.state->'central' IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (c CentralGone, err error) {
		err = r.Scan(&c.MachineID, &c.Hostname, &c.AgentVersion, &c.LastSeenAt, &c.CentralGone)
		c.LastSeenAt, c.Since = c.LastSeenAt.UTC(), c.Since.UTC()
		return c, err
	})
	sortCentrals(list)
	return list, err
}

// CentralsGone, na memória.
func (m *Memory) CentralsGone(context.Context) ([]CentralGone, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var list []CentralGone
	for id, mm := range m.machines {
		if !mm.retiredAt.IsZero() || mm.state == nil || mm.state.Central == nil {
			continue
		}
		c := CentralGone{MachineID: id, AgentVersion: mm.agentVersion, LastSeenAt: mm.lastSeenAt, CentralGone: *mm.state.Central}
		if mm.inventory != nil {
			c.Hostname = mm.inventory.OS.Hostname
		}
		list = append(list, c)
	}
	sortCentrals(list)
	return list, nil
}

func sortCentrals(list []CentralGone) {
	slices.SortFunc(list, func(a, b CentralGone) int {
		if c := b.Since.Compare(a.Since); c != 0 {
			return c
		}
		return strings.Compare(a.MachineID, b.MachineID)
	})
}
