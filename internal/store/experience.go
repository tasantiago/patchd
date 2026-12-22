package store

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// MachineExperience: a demora para ligar e as quedas de um computador (migração 0127, docs/lentidao.md).
type MachineExperience struct {
	MachineID string
	Data      protocol.Experience
	SeenAt    time.Time
}

// SaveExperience guarda a última leitura. A mesma, repetida em cada check-in, não grava de novo.
func (p *Postgres) SaveExperience(ctx context.Context, m MachineExperience) error {
	texto.CleanAll(&m.Data)
	data, err := json.Marshal(m.Data)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO machine_experience AS e (machine_id, data, seen_at) VALUES ($1, $2, $3)
		ON CONFLICT (machine_id) DO UPDATE SET data = excluded.data, seen_at = excluded.seen_at WHERE e.data IS DISTINCT FROM excluded.data`,
		m.MachineID, data, m.SeenAt)
	return err
}

// Experiences: as do parque (sem as aposentadas) lidas desde since.
func (p *Postgres) Experiences(ctx context.Context, since time.Time) ([]MachineExperience, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT e.machine_id, e.data, e.seen_at FROM machine_experience e JOIN machines m ON m.id = e.machine_id
		WHERE m.retired_at IS NULL AND e.seen_at >= $1 ORDER BY e.machine_id`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (m MachineExperience, err error) {
		var data []byte
		if err = r.Scan(&m.MachineID, &data, &m.SeenAt); err != nil {
			return m, err
		}
		m.SeenAt = m.SeenAt.UTC()
		return m, json.Unmarshal(data, &m.Data)
	})
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) SaveExperience(_ context.Context, x MachineExperience) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.experience == nil {
		m.experience = map[string]MachineExperience{}
	}
	texto.CleanAll(&x.Data)
	x.SeenAt = x.SeenAt.UTC()
	m.experience[x.MachineID] = x
	return nil
}

func (m *Memory) Experiences(_ context.Context, since time.Time) ([]MachineExperience, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []MachineExperience{}
	for id, x := range m.experience {
		if mm := m.machines[id]; mm != nil && mm.retiredAt.IsZero() && !x.SeenAt.Before(since) {
			out = append(out, x)
		}
	}
	slices.SortFunc(out, func(a, b MachineExperience) int { return cmp.Compare(a.MachineID, b.MachineID) })
	return out, nil
}
