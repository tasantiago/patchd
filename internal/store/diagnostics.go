package store

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// MachineDiagnosis: um diagnóstico guardado (migração 0104, docs/diagnostico.md).
type MachineDiagnosis struct {
	JobID      int64
	MachineID  string
	By         string
	ReceivedAt time.Time
	Data       protocol.Diagnosis
}

// KeepDiagnostics: quantos diagnósticos ficam por máquina (para comparar com o de antes).
const KeepDiagnostics = 10

// SaveDiagnosis guarda o diagnóstico do job e apaga os mais antigos da máquina. O mesmo job de
// novo: fica o primeiro.
func (p *Postgres) SaveDiagnosis(ctx context.Context, d MachineDiagnosis) error {
	texto.CleanAll(&d.Data)
	raw, err := json.Marshal(d.Data)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err := tx.Exec(ctx, `
		INSERT INTO machine_diagnostics (job_id, machine_id, requested_by, received_at, data)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (job_id) DO NOTHING`, d.JobID, d.MachineID, d.By, d.ReceivedAt, raw); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM machine_diagnostics WHERE machine_id = $1 AND job_id NOT IN (
			SELECT job_id FROM machine_diagnostics WHERE machine_id = $1 ORDER BY received_at DESC, job_id DESC LIMIT $2)`,
		d.MachineID, KeepDiagnostics); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func scanDiagnosis(r pgx.CollectableRow) (MachineDiagnosis, error) {
	var d MachineDiagnosis
	var raw []byte
	if err := r.Scan(&d.JobID, &d.MachineID, &d.By, &d.ReceivedAt, &raw); err != nil {
		return d, err
	}
	d.ReceivedAt = d.ReceivedAt.UTC()
	return d, json.Unmarshal(raw, &d.Data)
}

// Diagnostics: os diagnósticos da máquina, do mais novo para o mais antigo.
func (p *Postgres) Diagnostics(ctx context.Context, machineID string) ([]MachineDiagnosis, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT job_id, machine_id, requested_by, received_at, data FROM machine_diagnostics
		WHERE machine_id = $1 ORDER BY received_at DESC, job_id DESC`, machineID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDiagnosis)
}

// --- Memória -----------------------------------------------------------------------------

func (m *Memory) SaveDiagnosis(_ context.Context, d MachineDiagnosis) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.diagnostics, func(o MachineDiagnosis) bool { return o.JobID == d.JobID }) {
		return nil
	}
	texto.CleanAll(&d.Data)
	d.ReceivedAt = d.ReceivedAt.UTC()
	m.diagnostics = append(m.diagnostics, d)
	mine := m.diagnosticsOf(d.MachineID)
	if len(mine) > KeepDiagnostics {
		for _, old := range mine[KeepDiagnostics:] {
			m.diagnostics = slices.DeleteFunc(m.diagnostics, func(o MachineDiagnosis) bool { return o.JobID == old.JobID })
		}
	}
	return nil
}

func (m *Memory) diagnosticsOf(id string) []MachineDiagnosis {
	out := []MachineDiagnosis{}
	for _, d := range m.diagnostics {
		if d.MachineID == id {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b MachineDiagnosis) int {
		return cmp.Or(b.ReceivedAt.Compare(a.ReceivedAt), cmp.Compare(b.JobID, a.JobID))
	})
	return out
}

func (m *Memory) Diagnostics(_ context.Context, machineID string) ([]MachineDiagnosis, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.diagnosticsOf(machineID), nil
}
