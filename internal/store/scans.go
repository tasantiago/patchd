package store

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/tasantiago/patchd/internal/protocol"
)

// LatestScans: a última busca de cada uma destas máquinas, numa consulta só. Quem não tem busca fica de fora.
func (p *Postgres) LatestScans(ctx context.Context, ids []string) (map[string]protocol.PatchScanReport, error) {
	out := make(map[string]protocol.PatchScanReport, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, r.report FROM machines m
		JOIN scan_reports r ON r.id = m.current_scan_id
		WHERE m.id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var body []byte
		if err := rows.Scan(&id, &body); err != nil {
			return nil, err
		}
		var rep protocol.PatchScanReport
		if err := json.Unmarshal(body, &rep); err != nil {
			return nil, fmt.Errorf("busca guardada de %s ilegível: %w", id, err)
		}
		out[id] = rep
	}
	return out, rows.Err()
}

// LatestScans na memória.
func (m *Memory) LatestScans(_ context.Context, ids []string) (map[string]protocol.PatchScanReport, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]protocol.PatchScanReport{}
	for _, id := range ids {
		if mm := m.machines[id]; mm != nil && mm.scan != nil {
			out[id] = *mm.scan
		}
	}
	return out, nil
}

// MacCount: quantos Macs há no parque, pelo sistema do inventário ("macOS"; nos antigos, "Mac OS X").
func (p *Postgres) MacCount(ctx context.Context) (n int, err error) {
	err = p.pool.QueryRow(ctx, `
		SELECT count(*) FROM machines m
		JOIN inventory_reports i ON i.id = m.current_inventory_id
		WHERE m.retired_at IS NULL AND lower(i.os_name) LIKE 'mac%'`).Scan(&n)
	return n, err
}

// MacCount na memória.
func (m *Memory) MacCount(context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, mm := range m.machines {
		if mm.retiredAt.IsZero() && mm.inventory != nil && strings.HasPrefix(strings.ToLower(mm.inventory.OS.Name), "mac") {
			n++
		}
	}
	return n, nil
}

// LinuxCount: quantos computadores com Linux há no parque: os que não são Mac nem Windows.
func (p *Postgres) LinuxCount(ctx context.Context) (n int, err error) {
	err = p.pool.QueryRow(ctx, `
		SELECT count(*) FROM machines m
		JOIN inventory_reports i ON i.id = m.current_inventory_id
		WHERE m.retired_at IS NULL AND i.os_name <> '' AND lower(i.os_name) NOT LIKE 'mac%' AND lower(i.os_name) NOT LIKE '%windows%'`).Scan(&n)
	return n, err
}

// LinuxCount na memória.
func (m *Memory) LinuxCount(context.Context) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := 0
	for _, mm := range m.machines {
		if !mm.retiredAt.IsZero() || mm.inventory == nil {
			continue
		}
		if name := strings.ToLower(mm.inventory.OS.Name); name != "" && !strings.HasPrefix(name, "mac") && !strings.Contains(name, "windows") {
			n++
		}
	}
	return n, nil
}
