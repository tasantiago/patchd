package store

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// BaitHit é um disparo das iscas de um computador (migração 0123, docs/isca.md).
type BaitHit struct {
	ID         int64
	MachineID  string
	ReceivedAt time.Time
	protocol.BaitHit
}

// BaitFilter: MachineID vazio, todas; Since, os recebidos desde então.
type BaitFilter struct {
	MachineID string
	Since     time.Time
	Limit     int
}

// SaveBaitHits guarda os disparos que o agente informou. O que já estava guardado fica como está.
func (p *Postgres) SaveBaitHits(ctx context.Context, machineID string, hits []protocol.BaitHit, at time.Time) (added int, err error) {
	for _, h := range hits {
		texto.CleanAll(&h)
		if h.What == nil {
			h.What = []string{}
		}
		writers, err := json.Marshal(append([]protocol.BaitWriter{}, h.Writers...))
		if err != nil {
			return added, err
		}
		t, err := p.pool.Exec(ctx, `
			INSERT INTO bait_hits (machine_id, at, received_at, folder, what, writers, isolated, error) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
			ON CONFLICT (machine_id, at) DO NOTHING`, machineID, h.At, at, h.Folder, h.What, writers, h.Isolated, h.Error)
		if err != nil {
			return added, err
		}
		added += int(t.RowsAffected())
	}
	return added, nil
}

// BaitHits: do mais novo para o mais antigo.
func (p *Postgres) BaitHits(ctx context.Context, f BaitFilter) ([]BaitHit, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, at, received_at, folder, what, writers, isolated, error FROM bait_hits
		WHERE ($1 = '' OR machine_id = $1) AND received_at >= $2 ORDER BY received_at DESC, id DESC LIMIT $3`, f.MachineID, f.Since, limitOr(f.Limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (h BaitHit, err error) {
		var writers []byte
		if err = r.Scan(&h.ID, &h.MachineID, &h.At, &h.ReceivedAt, &h.Folder, &h.What, &writers, &h.Isolated, &h.Error); err != nil {
			return h, err
		}
		h.At, h.ReceivedAt = h.At.UTC(), h.ReceivedAt.UTC()
		return h, json.Unmarshal(writers, &h.Writers)
	})
}

// mergeBaits: na mescla, os disparos seguem com o equipamento.
func mergeBaits(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string) error {
	if _, err := tx.Exec(ctx, `UPDATE bait_hits b SET machine_id = $2 WHERE machine_id = $1 AND NOT EXISTS (SELECT 1 FROM bait_hits o WHERE o.machine_id = $2 AND o.at = b.at)`, source, target); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM bait_hits WHERE machine_id = $1`, source)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) SaveBaitHits(_ context.Context, machineID string, hits []protocol.BaitHit, at time.Time) (added int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, h := range hits {
		if slices.ContainsFunc(m.baits, func(b BaitHit) bool { return b.MachineID == machineID && b.At.Equal(h.At) }) {
			continue
		}
		texto.CleanAll(&h)
		m.baits = append(m.baits, BaitHit{ID: int64(len(m.baits) + 1), MachineID: machineID, ReceivedAt: at.UTC(), BaitHit: h})
		added++
	}
	return added, nil
}

func (m *Memory) BaitHits(_ context.Context, f BaitFilter) ([]BaitHit, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []BaitHit{}
	for _, h := range slices.Backward(m.baits) {
		if (f.MachineID == "" || h.MachineID == f.MachineID) && !h.ReceivedAt.Before(f.Since) {
			out = append(out, h)
		}
	}
	return out[:min(len(out), limitOr(f.Limit, 200))], nil
}

func (m *Memory) mergeBaits(source, target string) {
	for i := range m.baits {
		if m.baits[i].MachineID == source {
			m.baits[i].MachineID = target
		}
	}
}
