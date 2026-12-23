package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O que a visita ao prédio lê do parque inteiro de uma vez (docs/visita.md).

// MachineHealth é o hardware como o último diagnóstico o viu.
type MachineHealth struct {
	MachineID  string
	ReceivedAt time.Time
	Disks      []protocol.DiagDisk
	Battery    *protocol.DiagBattery
	LinkMbps   int // a velocidade do cabo; 0: não se sabe
	Drops      int // quantas vezes a rede caiu e voltou em protocol.DiagDropDays dias
}

// HealthReadings: o do diagnóstico mais novo de cada máquina, desde since.
func (p *Postgres) HealthReadings(ctx context.Context, since time.Time) ([]MachineHealth, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT DISTINCT ON (machine_id) machine_id, received_at, coalesce(data->'disk_health', '[]'), coalesce(data->'battery', 'null'),
		       coalesce((data#>>'{network,link_mbps}')::int, 0), coalesce((data#>>'{network,drops,count}')::int, 0)
		FROM machine_diagnostics WHERE received_at >= $1 ORDER BY machine_id, received_at DESC, job_id DESC`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (h MachineHealth, err error) {
		var disks, battery []byte
		if err = r.Scan(&h.MachineID, &h.ReceivedAt, &disks, &battery, &h.LinkMbps, &h.Drops); err != nil {
			return h, err
		}
		h.ReceivedAt = h.ReceivedAt.UTC()
		if err = json.Unmarshal(disks, &h.Disks); err != nil {
			return h, err
		}
		return h, json.Unmarshal(battery, &h.Battery)
	})
}

// PinnedNotes: as anotações fixadas do parque, por máquina, da mais nova para a mais antiga.
func (p *Postgres) PinnedNotes(ctx context.Context) ([]MachineNote, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, created_at, created_by, body, pinned FROM machine_notes WHERE pinned AND removed_at IS NULL ORDER BY machine_id, id DESC LIMIT 5000`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n MachineNote, err error) {
		err = r.Scan(&n.ID, &n.MachineID, &n.At, &n.By, &n.Text, &n.Pinned)
		n.At = n.At.UTC()
		return n, err
	})
}

func (m *Memory) HealthReadings(_ context.Context, since time.Time) ([]MachineHealth, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	last := map[string]MachineDiagnosis{}
	for _, d := range m.diagnostics {
		if o, ok := last[d.MachineID]; !d.ReceivedAt.Before(since) && (!ok || d.ReceivedAt.After(o.ReceivedAt) || d.ReceivedAt.Equal(o.ReceivedAt) && d.JobID > o.JobID) {
			last[d.MachineID] = d
		}
	}
	out := []MachineHealth{}
	for id, d := range last {
		h := MachineHealth{MachineID: id, ReceivedAt: d.ReceivedAt, Disks: d.Data.DiskHealth, Battery: d.Data.Battery}
		if n := d.Data.Network; n != nil {
			if h.LinkMbps = n.LinkMbps; n.Drops != nil {
				h.Drops = n.Drops.Count
			}
		}
		out = append(out, h)
	}
	slices.SortFunc(out, func(a, b MachineHealth) int { return strings.Compare(a.MachineID, b.MachineID) })
	return out, nil
}

func (m *Memory) PinnedNotes(context.Context) ([]MachineNote, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []MachineNote{}
	for _, n := range slices.Backward(m.notes) {
		if n.Pinned {
			out = append(out, n)
		}
	}
	slices.SortStableFunc(out, func(a, b MachineNote) int { return strings.Compare(a.MachineID, b.MachineID) })
	return out, nil
}
