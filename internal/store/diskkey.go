package store

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/texto"
)

// Os estados de uma chave guardada.
const (
	DiskKeyActive   = "ativa"
	DiskKeyReplaced = "substituida"
	DiskKeyStale    = "invalida" // o Mac disse que ela não abre mais o disco
)

// DiskKey é uma chave de recuperação do FileVault de um Mac, guardada (migração 0137, docs/filevault.md).
type DiskKey struct {
	ID             int64
	MachineID      string
	State          string
	Escrow         []byte // o envelope (diskkey.Seal)
	EscrowKeyID    string
	JobID          int64      // o pedido que a fez
	MadeAt         time.Time  // pelo relógio do Mac
	CreatedAt      time.Time  // quando chegou à guarda
	UpdatedAt      time.Time  // quando entrou neste estado
	CheckedAt      *time.Time // a última vez que o Mac confirmou que ela abre o disco
	Reveals        int
	LastRevealedAt *time.Time
	LastRevealedBy string
}

const diskKeyColumns = `id, machine_id, state, escrow, escrow_key_id, job_id, made_at, created_at, updated_at, checked_at, reveals, last_revealed_at, last_revealed_by`

func scanDiskKey(r pgx.CollectableRow) (k DiskKey, err error) {
	err = r.Scan(&k.ID, &k.MachineID, &k.State, &k.Escrow, &k.EscrowKeyID, &k.JobID, &k.MadeAt, &k.CreatedAt, &k.UpdatedAt, &k.CheckedAt, &k.Reveals, &k.LastRevealedAt, &k.LastRevealedBy)
	k.MadeAt, k.CreatedAt, k.UpdatedAt, k.CheckedAt, k.LastRevealedAt = k.MadeAt.UTC(), k.CreatedAt.UTC(), k.UpdatedAt.UTC(), utc(k.CheckedAt), utc(k.LastRevealedAt)
	return k, err
}

// AddDiskKey guarda a chave que o Mac mandou: ela passa a ser a que vale, e a de antes, substituída. added falso: esta já estava
// guardada (o Mac não soube que ela chegou).
func (p *Postgres) AddDiskKey(ctx context.Context, k DiskKey) (added bool, err error) {
	err = pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		var id string
		if err := tx.QueryRow(ctx, `SELECT id FROM machines WHERE id = $1 FOR UPDATE`, k.MachineID).Scan(&id); errors.Is(err, pgx.ErrNoRows) {
			return ErrMachineNotFound
		} else if err != nil {
			return err
		}
		var had bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM disk_keys WHERE machine_id = $1 AND escrow = $2)`, k.MachineID, k.Escrow).Scan(&had); err != nil || had {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE disk_keys SET state = 'substituida', updated_at = $2 WHERE machine_id = $1 AND state = 'ativa'`, k.MachineID, k.CreatedAt); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO disk_keys (machine_id, state, escrow, escrow_key_id, job_id, made_at, created_at, updated_at) VALUES ($1, 'ativa', $2, $3, $4, $5, $6, $6)`,
			k.MachineID, k.Escrow, k.EscrowKeyID, k.JobID, k.MadeAt, k.CreatedAt)
		added = err == nil
		return err
	})
	return added && err == nil, err
}

// DiskKeys: as do computador, da mais nova para a mais antiga.
func (p *Postgres) DiskKeys(ctx context.Context, machineID string) ([]DiskKey, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+diskKeyColumns+` FROM disk_keys WHERE machine_id = $1 ORDER BY id DESC LIMIT 50`, machineID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDiskKey)
}

// ActiveDiskKeys: a que vale de cada computador, sem o envelope.
func (p *Postgres) ActiveDiskKeys(ctx context.Context) ([]DiskKey, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, state, ''::bytea, escrow_key_id, job_id, made_at, created_at, updated_at, checked_at, reveals, last_revealed_at, last_revealed_by
		FROM disk_keys WHERE state = 'ativa' ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanDiskKey)
}

// MarkDiskKeyChecked guarda o que o Mac respondeu da chave: ela abre o disco, ou não abre mais.
func (p *Postgres) MarkDiskKeyChecked(ctx context.Context, machineID string, id int64, opens bool, at time.Time) error {
	if opens {
		_, err := p.pool.Exec(ctx, `UPDATE disk_keys SET checked_at = $3 WHERE machine_id = $1 AND id = $2`, machineID, id, at)
		return err
	}
	_, err := p.pool.Exec(ctx, `UPDATE disk_keys SET state = 'invalida', updated_at = $3 WHERE machine_id = $1 AND id = $2 AND state <> 'invalida'`, machineID, id, at)
	return err
}

// MarkDiskKeyRevealed conta uma revelação.
func (p *Postgres) MarkDiskKeyRevealed(ctx context.Context, id int64, by string, at time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE disk_keys SET reveals = reveals + 1, last_revealed_at = $2, last_revealed_by = $3 WHERE id = $1`, id, at, texto.Clean(by))
	return err
}

// mergeDiskKeys: na mescla, as chaves seguem com o equipamento. Vale a que chegou por último.
func mergeDiskKeys(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string, at time.Time) error {
	if _, err := tx.Exec(ctx, `
		UPDATE disk_keys SET state = 'substituida', updated_at = $3 WHERE machine_id IN ($1, $2) AND state = 'ativa'
		   AND id < (SELECT max(id) FROM disk_keys WHERE machine_id IN ($1, $2) AND state = 'ativa')`, source, target, at); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE disk_keys SET machine_id = $2 WHERE machine_id = $1`, source, target)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) AddDiskKey(_ context.Context, k DiskKey) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.machines[k.MachineID] == nil {
		return false, ErrMachineNotFound
	}
	if slices.ContainsFunc(m.diskKeys, func(x DiskKey) bool { return x.MachineID == k.MachineID && bytes.Equal(x.Escrow, k.Escrow) }) {
		return false, nil
	}
	for i := range m.diskKeys {
		if x := &m.diskKeys[i]; x.MachineID == k.MachineID && x.State == DiskKeyActive {
			x.State, x.UpdatedAt = DiskKeyReplaced, k.CreatedAt.UTC()
		}
	}
	m.diskKeys = append(m.diskKeys, DiskKey{ID: int64(len(m.diskKeys) + 1), MachineID: k.MachineID, State: DiskKeyActive, Escrow: slices.Clone(k.Escrow), EscrowKeyID: k.EscrowKeyID,
		JobID: k.JobID, MadeAt: k.MadeAt.UTC(), CreatedAt: k.CreatedAt.UTC(), UpdatedAt: k.CreatedAt.UTC()})
	return true, nil
}

func (m *Memory) DiskKeys(_ context.Context, machineID string) ([]DiskKey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []DiskKey{}
	for _, k := range slices.Backward(m.diskKeys) {
		if k.MachineID == machineID && len(out) < 50 {
			k.Escrow = slices.Clone(k.Escrow)
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *Memory) ActiveDiskKeys(context.Context) ([]DiskKey, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []DiskKey{}
	for _, k := range m.diskKeys {
		if k.State == DiskKeyActive {
			k.Escrow = []byte{}
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *Memory) MarkDiskKeyChecked(_ context.Context, machineID string, id int64, opens bool, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.diskKeys)) || m.diskKeys[id-1].MachineID != machineID {
		return nil
	}
	at = at.UTC()
	switch k := &m.diskKeys[id-1]; {
	case opens:
		k.CheckedAt = &at
	case k.State != DiskKeyStale:
		k.State, k.UpdatedAt = DiskKeyStale, at
	}
	return nil
}

func (m *Memory) MarkDiskKeyRevealed(_ context.Context, id int64, by string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id >= 1 && id <= int64(len(m.diskKeys)) {
		at = at.UTC()
		k := &m.diskKeys[id-1]
		k.Reveals, k.LastRevealedAt, k.LastRevealedBy = k.Reveals+1, &at, texto.Clean(by)
	}
	return nil
}

func (m *Memory) mergeDiskKeys(source, target string, at time.Time) {
	last := int64(0)
	for _, k := range m.diskKeys {
		if (k.MachineID == source || k.MachineID == target) && k.State == DiskKeyActive {
			last = k.ID
		}
	}
	for i := range m.diskKeys {
		k := &m.diskKeys[i]
		if k.MachineID != source && k.MachineID != target {
			continue
		}
		if k.State == DiskKeyActive && k.ID != last {
			k.State, k.UpdatedAt = DiskKeyReplaced, at.UTC()
		}
		k.MachineID = target
	}
}
