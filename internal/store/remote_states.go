package store

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/tasantiago/patchd/internal/protocol"
)

// RemoteAccessStates: o RustDesk de cada máquina ativa que o informou (docs/acesso-remoto.md),
// para a visão da frota.
func (p *Postgres) RemoteAccessStates(ctx context.Context) (map[string]protocol.RemoteAccessState, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, state->'remote_access' FROM machines
		WHERE retired_at IS NULL AND state ? 'remote_access' AND jsonb_typeof(state->'remote_access') = 'object'`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]protocol.RemoteAccessState{}
	for rows.Next() {
		var id string
		var body []byte
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		var s protocol.RemoteAccessState
		if err := json.Unmarshal(body, &s); err != nil {
			return nil, fmt.Errorf("acesso remoto da máquina %s ilegível: %w", id, err)
		}
		out[id] = s
	}
	return out, rows.Err()
}

// RemoteAccessStates na memória.
func (m *Memory) RemoteAccessStates(ctx context.Context) (map[string]protocol.RemoteAccessState, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]protocol.RemoteAccessState{}
	for id, mm := range m.machines {
		if mm.retiredAt.IsZero() && mm.state != nil && mm.state.RemoteAccess != nil {
			out[id] = *mm.state.RemoteAccess
		}
	}
	return out, nil
}
