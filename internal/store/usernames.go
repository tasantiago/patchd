package store

import (
	"context"
	"strings"
	"time"
)

// UserDisplayNames: o nome de exibição (o do AD, que o agente lê) de cada conta conectada nas
// máquinas, pela última coleta de cada uma. Duas chaves por conta: a conta em minúsculas
// (DOMINIO\usuario, a mais recente do parque) e DisplayNameKey(máquina, conta), a daquela
// máquina, para a conta sem domínio (Mac e Linux: a "ana" de um computador não é a de outro).
// Quem não está conectado em máquina nenhuma agora fica de fora: as telas mostram só a conta.
func (p *Postgres) UserDisplayNames(ctx context.Context) (map[string]string, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, u->>'account', u->>'display_name'
		FROM machines m,
		     jsonb_array_elements(CASE WHEN jsonb_typeof(m.state->'users') = 'array' THEN m.state->'users' ELSE '[]'::jsonb END) u
		WHERE m.retired_at IS NULL AND coalesce(u->>'account', '') <> '' AND coalesce(u->>'display_name', '') <> ''
		ORDER BY m.state_at DESC NULLS LAST, m.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]string{}
	for rows.Next() {
		var id, acc, name string
		if err := rows.Scan(&id, &acc, &name); err != nil {
			return nil, err
		}
		if k := strings.ToLower(acc); out[k] == "" {
			out[k] = name // a coleta mais recente do parque vem primeiro
		}
		if k := DisplayNameKey(id, acc); out[k] == "" {
			out[k] = name
		}
	}
	return out, rows.Err()
}

// DisplayNameKey: a chave do nome de exibição da conta numa máquina (UserDisplayNames).
func DisplayNameKey(machineID, account string) string {
	return machineID + "\x00" + strings.ToLower(account)
}

// UserDisplayNames (memória).
func (m *Memory) UserDisplayNames(context.Context) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]string{}
	at := map[string]time.Time{}
	for id, mm := range m.machines {
		if mm.state == nil || !mm.retiredAt.IsZero() {
			continue
		}
		for _, u := range mm.state.Users {
			k := strings.ToLower(u.Account)
			if k == "" || u.DisplayName == "" {
				continue
			}
			if prev, ok := at[k]; ok && !mm.stateAt.After(prev) {
				continue
			}
			out[k], at[k] = u.DisplayName, mm.stateAt
		}
		for _, u := range mm.state.Users {
			if k := DisplayNameKey(id, u.Account); u.Account != "" && u.DisplayName != "" && out[k] == "" {
				out[k] = u.DisplayName
			}
		}
	}
	return out, nil
}
