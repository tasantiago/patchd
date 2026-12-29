package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/biosauto"
)

// O que o patchd faz sozinho na BIOS (docs/bios-rotacao.md).
const (
	BIOSAutoPassword = "senha"
	BIOSAutoStandard = "padrao"
)

// BIOSHolds lista as paradas de um tipo, também as já soltas.
func (p *Postgres) BIOSHolds(ctx context.Context, kind string) ([]biosauto.Hold, error) {
	rows, err := p.pool.Query(ctx, `SELECT scope, reason, held_at, resumed_at, resumed_by FROM bios_auto_holds WHERE kind = $1 ORDER BY scope COLLATE "C"`, kind)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (biosauto.Hold, error) {
		var h biosauto.Hold
		var resumed *time.Time
		err := r.Scan(&h.Scope, &h.Reason, &h.HeldAt, &resumed, &h.ResumedBy)
		h.HeldAt = h.HeldAt.UTC()
		if resumed != nil {
			h.ResumedAt = resumed.UTC()
		}
		return h, err
	})
}

// HoldBIOSAuto guarda uma parada. A que já estava valendo fica como está.
func (p *Postgres) HoldBIOSAuto(ctx context.Context, kind string, s biosauto.Stop, at time.Time) (bool, error) {
	tag, err := p.pool.Exec(ctx, `
		INSERT INTO bios_auto_holds (kind, scope, reason, held_at) VALUES ($1, $2, $3, $4)
		ON CONFLICT (kind, scope) DO UPDATE SET reason = excluded.reason, held_at = excluded.held_at WHERE bios_auto_holds.resumed_at > bios_auto_holds.held_at`,
		kind, s.Scope, s.Reason, at)
	return tag.RowsAffected() == 1, err
}

// ResumeBIOSAuto solta uma parada. false: ela não existe, ou já estava solta.
func (p *Postgres) ResumeBIOSAuto(ctx context.Context, kind, scope, by string, at time.Time) (bool, error) {
	tag, err := p.pool.Exec(ctx, `
		UPDATE bios_auto_holds SET resumed_at = $3, resumed_by = $4 WHERE kind = $1 AND scope = $2 AND (resumed_at IS NULL OR resumed_at <= held_at)`, kind, scope, at, by)
	return tag.RowsAffected() == 1, err
}

// --- Memória ------------------------------------------------------------------------------

// BIOSHolds na memória.
func (m *Memory) BIOSHolds(_ context.Context, kind string) ([]biosauto.Hold, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []biosauto.Hold
	for k, h := range m.biosHolds {
		if k[0] == kind {
			out = append(out, h)
		}
	}
	slices.SortFunc(out, func(a, b biosauto.Hold) int { return cmp.Compare(a.Scope, b.Scope) })
	return out, nil
}

// HoldBIOSAuto na memória.
func (m *Memory) HoldBIOSAuto(_ context.Context, kind string, s biosauto.Stop, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := [2]string{kind, s.Scope}
	h := m.biosHolds[k]
	if h.On() {
		return false, nil
	}
	h.Scope, h.Reason, h.HeldAt = s.Scope, s.Reason, at
	if m.biosHolds == nil {
		m.biosHolds = map[[2]string]biosauto.Hold{}
	}
	m.biosHolds[k] = h
	return true, nil
}

// ResumeBIOSAuto na memória.
func (m *Memory) ResumeBIOSAuto(_ context.Context, kind, scope, by string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := [2]string{kind, scope}
	h := m.biosHolds[k]
	if !h.On() {
		return false, nil
	}
	h.ResumedAt, h.ResumedBy = at, by
	m.biosHolds[k] = h
	return true, nil
}

// BIOSSettingsBy lista os jobs que mudam parâmetros da BIOS pedidos por alguém, desde uma data, na ordem em que foram pedidos. É o que o padrão automático já fez.
func (p *Postgres) BIOSSettingsBy(ctx context.Context, by string, since time.Time) ([]JobRow, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, state, created_at, finished_at FROM jobs WHERE type = 'bios_settings' AND created_by = $1 AND created_at >= $2 ORDER BY id`, by, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (JobRow, error) {
		j := JobRow{Type: "bios_settings", CreatedBy: by}
		err := r.Scan(&j.ID, &j.MachineID, &j.State, &j.CreatedAt, &j.FinishedAt)
		j.CreatedAt, j.FinishedAt = j.CreatedAt.UTC(), utc(j.FinishedAt)
		return j, err
	})
}

// BIOSSettingsBy na memória.
func (m *Memory) BIOSSettingsBy(_ context.Context, by string, since time.Time) ([]JobRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []JobRow{}
	for _, j := range m.jobs {
		if j.Type == "bios_settings" && j.CreatedBy == by && !j.CreatedAt.Before(since) {
			out = append(out, j.JobRow)
		}
	}
	slices.SortFunc(out, func(a, b JobRow) int { return int(a.ID - b.ID) })
	return out, nil
}
