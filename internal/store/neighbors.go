package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tasantiago/patchd/internal/protocol"
)

// NeighborReports: os vizinhos que cada máquina ativa informou no último estado
// (docs/vizinhos.md), para o painel cruzar com o inventário.
func (p *Postgres) NeighborReports(ctx context.Context) (map[string][]protocol.Neighbor, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, state->'neighbors' FROM machines
		WHERE retired_at IS NULL AND state ? 'neighbors' AND jsonb_typeof(state->'neighbors') = 'array'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]protocol.Neighbor{}
	for rows.Next() {
		var id string
		var body []byte
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		var list []protocol.Neighbor
		if err := json.Unmarshal(body, &list); err != nil {
			return nil, fmt.Errorf("vizinhos da máquina %s ilegíveis: %w", id, err)
		}
		if len(list) > 0 {
			out[id] = list
		}
	}
	return out, rows.Err()
}

// NeighborReports na memória.
func (m *Memory) NeighborReports(ctx context.Context) (map[string][]protocol.Neighbor, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string][]protocol.Neighbor{}
	for id, mm := range m.machines {
		if mm.retiredAt.IsZero() && mm.state != nil && len(mm.state.Neighbors) > 0 {
			out[id] = append([]protocol.Neighbor(nil), mm.state.Neighbors...)
		}
	}
	return out, nil
}
