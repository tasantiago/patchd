package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/texto"
)

// MachineNote é uma anotação da equipe sobre a máquina (migração 0108, docs/linha-do-tempo.md).
type MachineNote struct {
	ID        int64
	MachineID string
	At        time.Time
	By        string
	Text      string
	Pinned    bool
}

// MaxNote: o tamanho da anotação, em caracteres.
const MaxNote = 2000

// AddMachineNote grava a anotação. ok: a máquina existe.
func (p *Postgres) AddMachineNote(ctx context.Context, n MachineNote) (id int64, ok bool, err error) {
	texto.CleanAll(&n)
	err = p.pool.QueryRow(ctx, `
		INSERT INTO machine_notes (machine_id, created_at, created_by, body, pinned) SELECT id, $2, $3, $4, $5 FROM machines WHERE id = $1 RETURNING id`,
		n.MachineID, n.At, n.By, n.Text, n.Pinned).Scan(&id)
	if err == pgx.ErrNoRows {
		return 0, false, nil
	}
	return id, err == nil, err
}

// MachineNotes: as da máquina, da mais nova para a mais antiga.
func (p *Postgres) MachineNotes(ctx context.Context, machineID string) ([]MachineNote, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, created_at, created_by, body, pinned FROM machine_notes WHERE machine_id = $1 AND removed_at IS NULL ORDER BY id DESC LIMIT 500`, machineID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (n MachineNote, err error) {
		err = r.Scan(&n.ID, &n.MachineID, &n.At, &n.By, &n.Text, &n.Pinned)
		n.At = n.At.UTC()
		return n, err
	})
}

// PinMachineNote fixa (ou solta) a anotação no topo da página. ok: ela existe.
func (p *Postgres) PinMachineNote(ctx context.Context, machineID string, id int64, pinned bool) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE machine_notes SET pinned = $3 WHERE machine_id = $1 AND id = $2 AND removed_at IS NULL`, machineID, id, pinned)
	return t.RowsAffected() > 0, err
}

// RemoveMachineNote tira a anotação da tela (a linha fica, com quem tirou).
func (p *Postgres) RemoveMachineNote(ctx context.Context, machineID string, id int64, by string, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE machine_notes SET removed_at = $4, removed_by = $3 WHERE machine_id = $1 AND id = $2 AND removed_at IS NULL`,
		machineID, id, texto.Clean(by), at)
	return t.RowsAffected() > 0, err
}

func (m *Memory) AddMachineNote(_ context.Context, n MachineNote) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.machines[n.MachineID] == nil {
		return 0, false, nil
	}
	texto.CleanAll(&n)
	m.noteSeq++
	n.ID, n.At = m.noteSeq, n.At.UTC()
	m.notes = append(m.notes, n)
	return n.ID, true, nil
}

func (m *Memory) MachineNotes(_ context.Context, machineID string) ([]MachineNote, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []MachineNote{}
	for _, n := range slices.Backward(m.notes) {
		if n.MachineID == machineID {
			out = append(out, n)
		}
	}
	return out, nil
}

func (m *Memory) noteIndex(machineID string, id int64) int {
	return slices.IndexFunc(m.notes, func(n MachineNote) bool { return n.ID == id && n.MachineID == machineID })
}

func (m *Memory) PinMachineNote(_ context.Context, machineID string, id int64, pinned bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.noteIndex(machineID, id)
	if i < 0 {
		return false, nil
	}
	m.notes[i].Pinned = pinned
	return true, nil
}

func (m *Memory) RemoveMachineNote(_ context.Context, machineID string, id int64, _ string, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.noteIndex(machineID, id)
	if i < 0 {
		return false, nil
	}
	m.notes = slices.Delete(m.notes, i, i+1)
	return true, nil
}
