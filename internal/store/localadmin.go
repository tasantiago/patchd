package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/texto"
)

// LocalAdminPassword é uma senha guardada do administrador local de um computador (migração 0125,
// docs/admin-local.md). Os estados são os da senha da BIOS (BIOSPending...).
type LocalAdminPassword struct {
	ID             int64
	MachineID      string
	Account        string // a conta de suporte de um Mac; "" é a de fábrica do Windows
	State          string
	Escrow         []byte // o envelope (adminpw.Seal)
	EscrowKeyID    string
	CreatedAt      time.Time
	CreatedBy      string
	UpdatedAt      time.Time
	JobID          int64
	Result         string
	Reveals        int
	LastRevealedAt *time.Time
	LastRevealedBy string
	RotateAt       *time.Time // quando a revelada tem de ser trocada
	OnJobID        int64      // o job que ligou a conta de fábrica para o atendimento em que ela foi vista
}

const localAdminColumns = `id, machine_id, account, state, escrow, escrow_key_id, created_at, created_by, updated_at, job_id, result, reveals, last_revealed_at, last_revealed_by, rotate_at, on_job_id`

func scanLocalAdmin(r pgx.CollectableRow) (l LocalAdminPassword, err error) {
	err = r.Scan(&l.ID, &l.MachineID, &l.Account, &l.State, &l.Escrow, &l.EscrowKeyID, &l.CreatedAt, &l.CreatedBy, &l.UpdatedAt, &l.JobID, &l.Result, &l.Reveals, &l.LastRevealedAt, &l.LastRevealedBy, &l.RotateAt, &l.OnJobID)
	l.CreatedAt, l.UpdatedAt, l.LastRevealedAt, l.RotateAt = l.CreatedAt.UTC(), l.UpdatedAt.UTC(), utc(l.LastRevealedAt), utc(l.RotateAt)
	return l, err
}

// CreateLocalAdmin guarda uma senha pendente, antes de ela ir para o computador. ok falso: já há uma
// pendente, ou o computador não está no parque.
func (p *Postgres) CreateLocalAdmin(ctx context.Context, l LocalAdminPassword) (id int64, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `
		INSERT INTO local_admin_passwords (machine_id, state, escrow, escrow_key_id, created_at, created_by, updated_at, account)
		SELECT id, 'pendente', $2, $3, $4, $5, $4, $6 FROM machines WHERE id = $1 AND retired_at IS NULL
		ON CONFLICT (machine_id) WHERE state = 'pendente' DO NOTHING RETURNING id`, l.MachineID, l.Escrow, l.EscrowKeyID, l.CreatedAt, texto.Clean(l.CreatedBy), l.Account).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// AttachLocalAdminJob liga a pendente ao job que a leva.
func (p *Postgres) AttachLocalAdminJob(ctx context.Context, id, jobID int64) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE local_admin_passwords SET job_id = $2 WHERE id = $1 AND state = 'pendente' AND job_id = 0`, id, jobID)
	return t.RowsAffected() > 0, err
}

// SettleLocalAdmin fecha a pendente: ativa (e a anterior vira substituída), incerta ou falhou. Só vale
// para a linha ainda pendente com esse job (0: nem chegou a ter um).
func (p *Postgres) SettleLocalAdmin(ctx context.Context, id, jobID int64, state, result string, at time.Time) (bool, error) {
	if !localAdminFinal(state) {
		return false, fmt.Errorf("estado de fechamento inválido %q", state)
	}
	changed := false
	err := pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		var machine string
		err := tx.QueryRow(ctx, `SELECT machine_id FROM local_admin_passwords WHERE id = $1 AND state = 'pendente' AND job_id = $2 FOR UPDATE`, id, jobID).Scan(&machine)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if state == BIOSActive { // a nova vale: a anterior e as incertas não valem mais
			if _, err := tx.Exec(ctx, `UPDATE local_admin_passwords SET state = 'substituida', updated_at = $2 WHERE machine_id = $1 AND state IN ('ativa', 'incerta')`, machine, at); err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE local_admin_passwords SET state = $2, result = $3, updated_at = $4 WHERE id = $1`, id, state, texto.Clean(result), at)
		changed = err == nil
		return err
	})
	return changed && err == nil, err
}

func localAdminFinal(state string) bool {
	return state == BIOSActive || state == BIOSUncertain || state == BIOSFailed
}

// LocalAdminPasswords: as do computador, da mais nova para a mais antiga.
func (p *Postgres) LocalAdminPasswords(ctx context.Context, machineID string) ([]LocalAdminPassword, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+localAdminColumns+` FROM local_admin_passwords WHERE machine_id = $1 ORDER BY id DESC LIMIT 50`, machineID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanLocalAdmin)
}

// LocalAdminLatest: de cada computador, a ativa e a mais nova (que pode ser a mesma), sem o envelope. É
// o que a troca automática olha.
func (p *Postgres) LocalAdminLatest(ctx context.Context) ([]LocalAdminPassword, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, account, state, ''::bytea, escrow_key_id, created_at, created_by, updated_at, job_id, result, reveals, last_revealed_at, last_revealed_by, rotate_at, on_job_id
		FROM local_admin_passwords l
		WHERE state IN ('ativa', 'pendente') OR id = (SELECT max(id) FROM local_admin_passwords x WHERE x.machine_id = l.machine_id) ORDER BY id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanLocalAdmin)
}

// MarkLocalAdminRevealed conta uma revelação e marca a hora de trocar. Outra revelação só adianta a hora marcada, nunca a atrasa.
func (p *Postgres) MarkLocalAdminRevealed(ctx context.Context, id int64, by string, at, rotate time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE local_admin_passwords SET reveals = reveals + 1, last_revealed_at = $2, last_revealed_by = $3, rotate_at = least(rotate_at, $4) WHERE id = $1`,
		id, at, texto.Clean(by), rotate)
	return err
}

// AttachLocalAdminOn anota o job que liga a conta de fábrica enquanto esta senha vale.
func (p *Postgres) AttachLocalAdminOn(ctx context.Context, id, jobID int64) error {
	_, err := p.pool.Exec(ctx, `UPDATE local_admin_passwords SET on_job_id = $2 WHERE id = $1`, id, jobID)
	return err
}

// LocalAdminRevealedDue: os computadores com uma senha revelada na hora de trocar, e que falaram com o servidor desde seen.
func (p *Postgres) LocalAdminRevealedDue(ctx context.Context, now, seen time.Time) ([]string, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id FROM machines WHERE retired_at IS NULL AND last_seen_at >= $2
		  AND id IN (SELECT machine_id FROM local_admin_passwords WHERE rotate_at <= $1 AND state IN ('ativa', 'incerta')) ORDER BY id`, now, seen)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// mergeLocalAdmin: na mescla, as senhas seguem com o equipamento. A ativa mais nova vale; as outras ficam
// como substituídas, e a pendente do registro incorporado, como incerta.
func mergeLocalAdmin(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string, at time.Time) error {
	for _, q := range []string{
		`UPDATE local_admin_passwords SET state = 'incerta', updated_at = $3 WHERE machine_id = $1 AND state = 'pendente' AND $2 <> ''`,
		`UPDATE local_admin_passwords SET state = 'substituida', updated_at = $3 WHERE machine_id IN ($1, $2) AND state = 'ativa'
		   AND id < (SELECT max(id) FROM local_admin_passwords WHERE machine_id IN ($1, $2) AND state = 'ativa')`,
		`UPDATE local_admin_passwords SET machine_id = $2 WHERE machine_id = $1 AND $3::timestamptz IS NOT NULL`,
	} {
		if _, err := tx.Exec(ctx, q, source, target, at); err != nil {
			return err
		}
	}
	return nil
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) CreateLocalAdmin(_ context.Context, l LocalAdminPassword) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.machines[l.MachineID]
	if mm == nil || !mm.retiredAt.IsZero() || slices.ContainsFunc(m.localAdmin, func(x LocalAdminPassword) bool { return x.MachineID == l.MachineID && x.State == BIOSPending }) {
		return 0, false, nil
	}
	l = LocalAdminPassword{ID: int64(len(m.localAdmin) + 1), MachineID: l.MachineID, Account: l.Account, State: BIOSPending, Escrow: slices.Clone(l.Escrow), EscrowKeyID: l.EscrowKeyID,
		CreatedAt: l.CreatedAt.UTC(), CreatedBy: texto.Clean(l.CreatedBy), UpdatedAt: l.CreatedAt.UTC()}
	m.localAdmin = append(m.localAdmin, l)
	return l.ID, true, nil
}

func (m *Memory) AttachLocalAdminJob(_ context.Context, id, jobID int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.localAdmin)) || m.localAdmin[id-1].State != BIOSPending || m.localAdmin[id-1].JobID != 0 {
		return false, nil
	}
	m.localAdmin[id-1].JobID = jobID
	return true, nil
}

func (m *Memory) SettleLocalAdmin(_ context.Context, id, jobID int64, state, result string, at time.Time) (bool, error) {
	if !localAdminFinal(state) {
		return false, fmt.Errorf("estado de fechamento inválido %q", state)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.localAdmin)) || m.localAdmin[id-1].State != BIOSPending || m.localAdmin[id-1].JobID != jobID {
		return false, nil
	}
	l := &m.localAdmin[id-1]
	if state == BIOSActive {
		for i := range m.localAdmin {
			if x := &m.localAdmin[i]; x.MachineID == l.MachineID && (x.State == BIOSActive || x.State == BIOSUncertain) {
				x.State, x.UpdatedAt = BIOSReplaced, at.UTC()
			}
		}
	}
	l.State, l.Result, l.UpdatedAt = state, texto.Clean(result), at.UTC()
	return true, nil
}

func (m *Memory) LocalAdminPasswords(_ context.Context, machineID string) ([]LocalAdminPassword, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []LocalAdminPassword{}
	for _, l := range slices.Backward(m.localAdmin) {
		if l.MachineID == machineID && len(out) < 50 {
			l.Escrow = slices.Clone(l.Escrow)
			out = append(out, l)
		}
	}
	return out, nil
}

func (m *Memory) LocalAdminLatest(context.Context) ([]LocalAdminPassword, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	last := map[string]int64{}
	for _, l := range m.localAdmin {
		last[l.MachineID] = l.ID
	}
	out := []LocalAdminPassword{}
	for _, l := range m.localAdmin {
		if l.State == BIOSActive || l.State == BIOSPending || last[l.MachineID] == l.ID {
			l.Escrow = []byte{}
			out = append(out, l)
		}
	}
	return out, nil
}

func (m *Memory) MarkLocalAdminRevealed(_ context.Context, id int64, by string, at, rotate time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id >= 1 && id <= int64(len(m.localAdmin)) {
		at, rotate = at.UTC(), rotate.UTC()
		l := &m.localAdmin[id-1]
		if l.RotateAt == nil || rotate.Before(*l.RotateAt) {
			l.RotateAt = &rotate
		}
		l.Reveals, l.LastRevealedAt, l.LastRevealedBy = l.Reveals+1, &at, texto.Clean(by)
	}
	return nil
}

func (m *Memory) AttachLocalAdminOn(_ context.Context, id, jobID int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id >= 1 && id <= int64(len(m.localAdmin)) {
		m.localAdmin[id-1].OnJobID = jobID
	}
	return nil
}

func (m *Memory) LocalAdminRevealedDue(_ context.Context, now, seen time.Time) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for _, l := range m.localAdmin {
		mm := m.machines[l.MachineID]
		if l.RotateAt == nil || l.RotateAt.After(now) || l.State != BIOSActive && l.State != BIOSUncertain ||
			mm == nil || !mm.retiredAt.IsZero() || mm.lastSeenAt.Before(seen) || slices.Contains(out, l.MachineID) {
			continue
		}
		out = append(out, l.MachineID)
	}
	slices.Sort(out)
	return out, nil
}

func (m *Memory) mergeLocalAdmin(source, target string, at time.Time) {
	last := int64(0)
	for _, l := range m.localAdmin {
		if (l.MachineID == source || l.MachineID == target) && l.State == BIOSActive {
			last = l.ID
		}
	}
	for i := range m.localAdmin {
		l := &m.localAdmin[i]
		if l.MachineID != source && l.MachineID != target {
			continue
		}
		if l.MachineID == source && l.State == BIOSPending {
			l.State, l.UpdatedAt = BIOSUncertain, at.UTC()
		}
		if l.State == BIOSActive && l.ID != last {
			l.State, l.UpdatedAt = BIOSReplaced, at.UTC()
		}
		l.MachineID = target
	}
}
