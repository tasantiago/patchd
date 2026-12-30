package store

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
)

// BootFleetRow é por onde uma máquina da frota inicia (docs/bios-inicializacao.md), numa consulta só.
type BootFleetRow struct {
	Mode string               // o modo do firmware ("" = o inventário não diz)
	Boot *protocol.BootConfig // nil: a placa não mostrou a ordem
	Able bool                 // o agente anuncia o recurso pedido
	// O último job bios_boot (LastJob 0: nenhum).
	LastJob      int64
	LastState    string
	LastFinished *time.Time
}

// BootFleet devolve a ordem de inicialização de cada máquina da frota, sem as aposentadas. capability: o recurso que o agente tem de anunciar.
func (p *Postgres) BootFleet(ctx context.Context, capability string) (map[string]BootFleetRow, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, coalesce(h.fw->>'mode', ''), h.fw->'boot', coalesce($1 = ANY(m.capabilities), false)
		FROM machines m
		LEFT JOIN inventory_reports i ON i.id = m.current_inventory_id
		LEFT JOIN LATERAL (SELECT i.report->'hardware'->'firmware' AS fw OFFSET 0) h ON true
		WHERE m.retired_at IS NULL`, capability)
	if err != nil {
		return nil, err
	}
	out := map[string]BootFleetRow{}
	var id string
	var mode string
	var boot []byte
	var able bool
	if _, err = pgx.ForEachRow(rows, []any{&id, &mode, &boot, &able}, func() error {
		r := BootFleetRow{Mode: mode, Able: able}
		if len(boot) > 0 && string(boot) != "null" {
			if err := json.Unmarshal(boot, &r.Boot); err != nil {
				return fmt.Errorf("inicialização de %s: %w", id, err)
			}
		}
		out[id] = r
		return nil
	}); err != nil {
		return nil, err
	}
	last, err := p.pool.Query(ctx, `SELECT DISTINCT ON (machine_id) machine_id, id, state, finished_at FROM jobs WHERE type = 'bios_boot' ORDER BY machine_id, id DESC`)
	if err != nil {
		return nil, err
	}
	var j BootFleetRow
	_, err = pgx.ForEachRow(last, []any{&id, &j.LastJob, &j.LastState, &j.LastFinished}, func() error {
		if r, ok := out[id]; ok {
			r.LastJob, r.LastState, r.LastFinished = j.LastJob, j.LastState, j.LastFinished
			out[id] = r
		}
		return nil
	})
	return out, err
}

// BIOSSettingNames conta em quantas máquinas da frota cada configuração da BIOS aparece, pelo nome que o fabricante usa.
func (p *Postgres) BIOSSettingNames(ctx context.Context) (map[string]int, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT x.name, count(*)
		FROM machines m JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL (SELECT DISTINCT e.item ->> 'name' AS name -- a repetição sai dentro da máquina: count(DISTINCT m.id) ordenava o parque em disco
			FROM jsonb_array_elements(CASE WHEN jsonb_typeof(i.fw_detail -> 'settings') = 'array' THEN i.fw_detail -> 'settings' ELSE '[]'::jsonb END) AS e(item)
			WHERE e.item ->> 'name' IS NOT NULL) x
		WHERE m.retired_at IS NULL GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	out := map[string]int{}
	var name string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&name, &n}, func() error { out[name] = n; return nil })
	return out, err
}

// BootFleet na memória.
func (m *Memory) BootFleet(_ context.Context, capability string) (map[string]BootFleetRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]BootFleetRow{}
	for id, mm := range m.machines {
		if !mm.retiredAt.IsZero() {
			continue
		}
		r := BootFleetRow{Able: slices.Contains(mm.capabilities, capability)}
		if inv := mm.inventory; inv != nil && inv.Hardware != nil && inv.Hardware.Firmware != nil {
			r.Mode = inv.Hardware.Firmware.Mode
			if b := inv.Hardware.Firmware.Boot; b != nil {
				r.Boot = &protocol.BootConfig{Entries: slices.Clone(b.Entries), Current: b.Current}
			}
		}
		for _, j := range m.jobs {
			if j.MachineID == id && j.Type == "bios_boot" && j.ID > r.LastJob {
				r.LastJob, r.LastState, r.LastFinished = j.ID, j.State, j.FinishedAt
			}
		}
		out[id] = r
	}
	return out, nil
}

// BIOSSettingNames na memória.
func (m *Memory) BIOSSettingNames(context.Context) (map[string]int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]int{}
	for _, mm := range m.machines {
		if inv := mm.inventory; mm.retiredAt.IsZero() && inv != nil && inv.Hardware != nil && inv.Hardware.Firmware != nil {
			seen := map[string]bool{}
			for _, s := range inv.Hardware.Firmware.Settings {
				if !seen[s.Name] {
					seen[s.Name] = true
					out[s.Name]++
				}
			}
		}
	}
	return out, nil
}
