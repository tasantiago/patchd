package store

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// MachinePosture: a segurança de uma máquina, como o agente a mandou (migração 0105,
// docs/seguranca-dispositivos.md).
type MachinePosture struct {
	MachineID string
	Data      protocol.Posture
	Known     map[string]posture.Known // o último resultado conhecido de cada conferência
	ChangedAt time.Time                // quando os fatos mudaram
	SeenAt    time.Time                // quando o agente a confirmou
}

// PostureEvent: uma conferência que mudou numa máquina.
type PostureEvent struct {
	ID        int64
	MachineID string
	At        time.Time
	Check     string
	From, To  posture.Level
	Worse     bool
	Detail    string
}

// PostureEventFilter: MachineID vazio, todas; Since zero, desde sempre.
type PostureEventFilter struct {
	MachineID string
	Since     time.Time
	Worse     bool // só as que pioraram
	Limit     int
}

// keepPostureEvents: o histórico das mudanças fica por pouco mais de um ano.
const keepPostureEvents = 400 * 24 * time.Hour

func scanPosture(r pgx.CollectableRow) (MachinePosture, error) {
	var m MachinePosture
	var data, known []byte
	if err := r.Scan(&m.MachineID, &data, &known, &m.ChangedAt, &m.SeenAt); err != nil {
		return m, err
	}
	m.ChangedAt, m.SeenAt = m.ChangedAt.UTC(), m.SeenAt.UTC()
	if err := json.Unmarshal(data, &m.Data); err != nil {
		return m, err
	}
	return m, json.Unmarshal(known, &m.Known)
}

// Posture: a de uma máquina.
func (p *Postgres) Posture(ctx context.Context, machineID string) (MachinePosture, bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT machine_id, data, levels, changed_at, seen_at FROM machine_posture WHERE machine_id = $1`, machineID)
	if err != nil {
		return MachinePosture{}, false, err
	}
	l, err := pgx.CollectRows(rows, scanPosture)
	if err != nil || len(l) == 0 {
		return MachinePosture{}, false, err
	}
	return l[0], true, nil
}

// Postures: a de todas as máquinas do parque (sem as aposentadas).
func (p *Postgres) Postures(ctx context.Context) ([]MachinePosture, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT s.machine_id, s.data, s.levels, s.changed_at, s.seen_at
		FROM machine_posture s JOIN machines m ON m.id = s.machine_id WHERE m.retired_at IS NULL ORDER BY s.machine_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanPosture)
}

// SavePosture grava a coleta e as mudanças, juntas ou nada.
func (p *Postgres) SavePosture(ctx context.Context, m MachinePosture, events []PostureEvent) error {
	texto.CleanAll(&m.Data)
	data, err := json.Marshal(m.Data)
	if err != nil {
		return err
	}
	texto.CleanAll(&m.Known)
	known, err := json.Marshal(m.Known)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO machine_posture (machine_id, data, levels, changed_at, seen_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (machine_id) DO UPDATE SET data = $2, levels = $3, changed_at = $4, seen_at = $5`,
		m.MachineID, data, known, m.ChangedAt, m.SeenAt); err != nil {
		return err
	}
	for _, e := range events {
		if _, err := tx.Exec(ctx, `
			INSERT INTO machine_posture_events (machine_id, at, check_id, from_level, to_level, worse, detail) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
			m.MachineID, e.At, e.Check, string(e.From), string(e.To), e.Worse, texto.Clean(e.Detail)); err != nil {
			return err
		}
	}
	if len(events) > 0 {
		if _, err := tx.Exec(ctx, `DELETE FROM machine_posture_events WHERE machine_id = $1 AND at < $2`, m.MachineID, m.SeenAt.Add(-keepPostureEvents)); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// TouchPosture: a mesma postura, confirmada agora.
func (p *Postgres) TouchPosture(ctx context.Context, machineID string, at time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE machine_posture SET seen_at = $2 WHERE machine_id = $1`, machineID, at)
	return err
}

// PostureEvents: as mudanças, da mais nova para a mais antiga. Sem MachineID, só as das
// máquinas do parque.
func (p *Postgres) PostureEvents(ctx context.Context, f PostureEventFilter) ([]PostureEvent, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT e.id, e.machine_id, e.at, e.check_id, e.from_level, e.to_level, e.worse, e.detail
		FROM machine_posture_events e JOIN machines m ON m.id = e.machine_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR e.machine_id = $1) AND e.at >= $2 AND (e.worse OR NOT $3)
		ORDER BY e.id DESC LIMIT $4`, f.MachineID, f.Since, f.Worse, limitOr(f.Limit, 100))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (PostureEvent, error) {
		var e PostureEvent
		var from, to string
		err := r.Scan(&e.ID, &e.MachineID, &e.At, &e.Check, &from, &to, &e.Worse, &e.Detail)
		e.At, e.From, e.To = e.At.UTC(), posture.Level(from), posture.Level(to)
		return e, err
	})
}

func limitOr(n, def int) int {
	if n <= 0 {
		return def
	}
	return n
}

// --- Memória -----------------------------------------------------------------------------

type memPosture struct {
	rows   map[string]MachinePosture
	events []PostureEvent
}

func (m *Memory) Posture(_ context.Context, machineID string) (MachinePosture, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.posture.rows[machineID]
	return p, ok, nil
}

func (m *Memory) Postures(context.Context) ([]MachinePosture, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []MachinePosture{}
	for id, p := range m.posture.rows {
		if mm := m.machines[id]; mm != nil && mm.retiredAt.IsZero() {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b MachinePosture) int { return cmp.Compare(a.MachineID, b.MachineID) })
	return out, nil
}

func (m *Memory) SavePosture(_ context.Context, p MachinePosture, events []PostureEvent) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.posture.rows == nil {
		m.posture.rows = map[string]MachinePosture{}
	}
	texto.CleanAll(&p.Data)
	p.ChangedAt, p.SeenAt = p.ChangedAt.UTC(), p.SeenAt.UTC()
	m.posture.rows[p.MachineID] = p
	for _, e := range events {
		e.ID, e.MachineID, e.At, e.Detail = int64(len(m.posture.events)+1), p.MachineID, e.At.UTC(), texto.Clean(e.Detail)
		m.posture.events = append(m.posture.events, e)
	}
	return nil
}

func (m *Memory) TouchPosture(_ context.Context, machineID string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if p, ok := m.posture.rows[machineID]; ok {
		p.SeenAt = at.UTC()
		m.posture.rows[machineID] = p
	}
	return nil
}

func (m *Memory) PostureEvents(_ context.Context, f PostureEventFilter) ([]PostureEvent, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []PostureEvent{}
	for _, e := range slices.Backward(m.posture.events) {
		mm := m.machines[e.MachineID]
		if f.MachineID != "" && e.MachineID != f.MachineID || f.MachineID == "" && (mm == nil || !mm.retiredAt.IsZero()) ||
			e.At.Before(f.Since) || f.Worse && !e.Worse || len(out) == limitOr(f.Limit, 100) {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}
