package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// MachineHardware: o que o plano de renovação lê do inventário (docs/renovacao.md).
type MachineHardware struct {
	CPU    string
	Memory uint64
}

// FleetHardware: o processador e a memória de cada computador em uso. O relatório inteiro é lido; só a página da renovação chama.
func (p *Postgres) FleetHardware(ctx context.Context) (map[string]MachineHardware, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, coalesce(h.hw->>'cpu_model', ''), coalesce((h.hw->>'memory_bytes')::numeric, 0)::bigint
		FROM machines m JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL (SELECT i.report->'hardware' AS hw OFFSET 0) h
		WHERE m.retired_at IS NULL`)
	if err != nil {
		return nil, err
	}
	out := map[string]MachineHardware{}
	var id, cpu string
	var memory int64
	_, err = pgx.ForEachRow(rows, []any{&id, &cpu, &memory}, func() error {
		out[id] = MachineHardware{CPU: cpu, Memory: uint64(max(memory, 0))}
		return nil
	})
	return out, err
}

func (m *Memory) FleetHardware(context.Context) (map[string]MachineHardware, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]MachineHardware{}
	for id, mm := range m.machines {
		if inv := mm.inventory; mm.retiredAt.IsZero() && inv != nil && inv.Hardware != nil {
			out[id] = MachineHardware{CPU: inv.Hardware.CPUModel, Memory: inv.Hardware.MemoryBytes}
		}
	}
	return out, nil
}
