package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/provision"
)

// ProvisionBIOS é a senha da BIOS que o técnico digita no computador de uma ficha (docs/bios-senha.md, seção 15).
type ProvisionBIOS struct {
	OrderID     int64
	Escrow      []byte // o envelope (biospw.Seal), preso à ficha
	EscrowKeyID string
	CreatedAt   time.Time
	CreatedBy   string
	GuardID     int64 // a linha da guarda, desde que o computador voltou com ela; 0: ainda não
	ClosedAt    *time.Time
	MachineID   string // o computador em que ela deve estar; vazio: ainda não voltou (só em OpenProvisionBIOS)
}

const provisionBIOSSelect = `SELECT b.order_id, b.escrow, b.escrow_key_id, b.created_at, b.created_by, coalesce(b.guard_id, 0), b.closed_at, coalesce(` + provisionBIOSMachine + `, '')
	FROM provision_bios_passwords b JOIN provision_orders o ON o.id = b.order_id`

// provisionBIOSMachine: o computador que voltou. Cancelada, a ficha não espera mais ninguém: vale o de antes, que pode ter ficado com a senha.
const provisionBIOSMachine = `coalesce(o.new_machine_id, CASE WHEN o.state = 'cancelada' THEN o.machine_id END)`

func scanProvisionBIOS(r pgx.CollectableRow) (b ProvisionBIOS, err error) {
	err = r.Scan(&b.OrderID, &b.Escrow, &b.EscrowKeyID, &b.CreatedAt, &b.CreatedBy, &b.GuardID, &b.ClosedAt, &b.MachineID)
	b.CreatedAt, b.ClosedAt = b.CreatedAt.UTC(), utc(b.ClosedAt)
	return b, err
}

func oneProvisionBIOS(rows pgx.Rows, err error) (ProvisionBIOS, bool, error) {
	if err != nil {
		return ProvisionBIOS{}, false, err
	}
	b, err := pgx.CollectOneRow(rows, scanProvisionBIOS)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProvisionBIOS{}, false, nil
	}
	return b, err == nil, err
}

// ProvisionBIOS devolve a senha para digitar da ficha.
func (p *Postgres) ProvisionBIOS(ctx context.Context, order int64) (ProvisionBIOS, bool, error) {
	return oneProvisionBIOS(p.pool.Query(ctx, provisionBIOSSelect+` WHERE b.order_id = $1`, order))
}

// ReusableProvisionBIOS: a que outra ficha do mesmo computador gerou, e que ele pode ter na BIOS sem que a guarda saiba.
func (p *Postgres) ReusableProvisionBIOS(ctx context.Context, order int64) (ProvisionBIOS, bool, error) {
	return oneProvisionBIOS(p.pool.Query(ctx, provisionBIOSSelect+` JOIN provision_orders n ON n.id = $1
		WHERE b.order_id <> $1 AND b.closed_at IS NULL AND b.guard_id IS NULL
		  AND (o.serial <> '' AND o.serial = n.serial OR n.machine_id IN (o.machine_id, o.new_machine_id))
		ORDER BY b.created_at DESC LIMIT 1`, order))
}

// CreateProvisionBIOS guarda a senha da ficha. Se ela já tem uma, devolve essa (created = false): é a que o técnico viu. from: a ficha de onde a mesma senha
// veio, que deixa de responder por ela; 0: nenhuma.
func (p *Postgres) CreateProvisionBIOS(ctx context.Context, b ProvisionBIOS, from int64) (ProvisionBIOS, bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return ProvisionBIOS{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `INSERT INTO provision_bios_passwords (order_id, escrow, escrow_key_id, created_at, created_by) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (order_id) DO NOTHING`, b.OrderID, b.Escrow, b.EscrowKeyID, b.CreatedAt, b.CreatedBy)
	if err != nil {
		return ProvisionBIOS{}, false, err
	}
	created := tag.RowsAffected() == 1
	if created && from != 0 {
		if _, err := tx.Exec(ctx, `UPDATE provision_bios_passwords SET closed_at = $2 WHERE order_id = $1 AND closed_at IS NULL AND guard_id IS NULL`, from, b.CreatedAt); err != nil {
			return ProvisionBIOS{}, false, err
		}
	}
	out, _, err := oneProvisionBIOS(tx.Query(ctx, provisionBIOSSelect+` WHERE b.order_id = $1`, b.OrderID))
	if err != nil {
		return ProvisionBIOS{}, false, err
	}
	return out, created, tx.Commit(ctx)
}

// OpenProvisionBIOS: as que ainda não foram trocadas pela definitiva, de um computador ou, com machineID vazio, de todos os que já voltaram.
func (p *Postgres) OpenProvisionBIOS(ctx context.Context, machineID string) ([]ProvisionBIOS, error) {
	rows, err := p.pool.Query(ctx, provisionBIOSSelect+` WHERE b.closed_at IS NULL AND `+provisionBIOSMachine+` IS NOT NULL
		AND ($1 = '' OR `+provisionBIOSMachine+` = $1) ORDER BY b.order_id`, machineID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanProvisionBIOS)
}

// AdoptProvisionBIOS põe a senha da ficha na guarda, como a de hoje do computador b.MachineID, e já vista: quem a digitou a conhece. false: ele já tem uma, ou a
// ficha já entregou a dela.
func (p *Postgres) AdoptProvisionBIOS(ctx context.Context, order int64, b BIOSPassword) (BIOSPassword, bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return BIOSPassword{}, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var by string
	err = tx.QueryRow(ctx, `SELECT created_by FROM provision_bios_passwords WHERE order_id = $1 AND guard_id IS NULL AND closed_at IS NULL FOR UPDATE`, order).Scan(&by)
	if errors.Is(err, pgx.ErrNoRows) {
		return BIOSPassword{}, false, nil
	}
	if err != nil {
		return BIOSPassword{}, false, err
	}
	b, ok, err := insertActiveBIOS(ctx, tx, b)
	if err != nil || !ok {
		return BIOSPassword{}, false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE bios_passwords SET reveals = 1, last_revealed_at = $2, last_revealed_by = $3 WHERE id = $1`, b.ID, b.CreatedAt, by); err != nil {
		return BIOSPassword{}, false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE provision_bios_passwords SET guard_id = $2 WHERE order_id = $1`, order, b.ID); err != nil {
		return BIOSPassword{}, false, err
	}
	at := b.CreatedAt
	b.Reveals, b.LastRevealedAt, b.LastRevealedBy = 1, &at, by
	return b, true, tx.Commit(ctx)
}

// CloseProvisionBIOS: a senha da ficha já não é a do computador.
func (p *Postgres) CloseProvisionBIOS(ctx context.Context, order int64, at time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE provision_bios_passwords SET closed_at = $2 WHERE order_id = $1 AND closed_at IS NULL`, order, at)
	return err
}

// --- Memória --------------------------------------------------------------------------------

// provisionBIOS devolve a da ficha, com o computador. Quem chama tem a trava.
func (m *Memory) provisionBIOS(order int64) (ProvisionBIOS, bool) {
	b, ok := m.provision.bios[order]
	if o := m.provisionOrder(order); ok && o != nil {
		b.MachineID = o.NewMachineID
		if b.MachineID == "" && o.State == provision.Canceled {
			b.MachineID = o.MachineID
		}
	}
	b.Escrow = slices.Clone(b.Escrow)
	return b, ok
}

func (m *Memory) ProvisionBIOS(_ context.Context, order int64) (ProvisionBIOS, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	b, ok := m.provisionBIOS(order)
	return b, ok, nil
}

func (m *Memory) ReusableProvisionBIOS(_ context.Context, order int64) (out ProvisionBIOS, found bool, _ error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := m.provisionOrder(order)
	if n == nil {
		return out, false, nil
	}
	for id := range m.provision.bios {
		b, _ := m.provisionBIOS(id)
		o := m.provisionOrder(id)
		if id == order || b.ClosedAt != nil || b.GuardID != 0 || (o.Serial == "" || o.Serial != n.Serial) && (n.MachineID == "" || n.MachineID != o.MachineID && n.MachineID != o.NewMachineID) {
			continue
		}
		if !found || b.CreatedAt.After(out.CreatedAt) {
			out, found = b, true
		}
	}
	return out, found, nil
}

func (m *Memory) CreateProvisionBIOS(_ context.Context, b ProvisionBIOS, from int64) (ProvisionBIOS, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if have, ok := m.provisionBIOS(b.OrderID); ok {
		return have, false, nil
	}
	if m.provision.bios == nil {
		m.provision.bios = map[int64]ProvisionBIOS{}
	}
	b.Escrow, b.GuardID, b.ClosedAt = slices.Clone(b.Escrow), 0, nil
	m.provision.bios[b.OrderID] = b
	if old, ok := m.provision.bios[from]; ok && old.ClosedAt == nil && old.GuardID == 0 {
		at := b.CreatedAt
		old.ClosedAt = &at
		m.provision.bios[from] = old
	}
	b, _ = m.provisionBIOS(b.OrderID)
	return b, true, nil
}

func (m *Memory) OpenProvisionBIOS(_ context.Context, machineID string) ([]ProvisionBIOS, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []ProvisionBIOS
	for id := range m.provision.bios {
		if b, _ := m.provisionBIOS(id); b.ClosedAt == nil && b.MachineID != "" && (machineID == "" || b.MachineID == machineID) {
			out = append(out, b)
		}
	}
	slices.SortFunc(out, func(x, y ProvisionBIOS) int { return int(x.OrderID - y.OrderID) })
	return out, nil
}

func (m *Memory) AdoptProvisionBIOS(_ context.Context, order int64, b BIOSPassword) (BIOSPassword, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mine, ok := m.provision.bios[order]
	if !ok || mine.GuardID != 0 || mine.ClosedAt != nil {
		return BIOSPassword{}, false, nil
	}
	b, ok, err := m.insertActiveBIOS(b)
	if err != nil || !ok {
		return BIOSPassword{}, false, err
	}
	at, g := b.CreatedAt, &m.biosPasswords[b.ID-1]
	g.Reveals, g.LastRevealedAt, g.LastRevealedBy = 1, &at, mine.CreatedBy
	mine.GuardID = b.ID
	m.provision.bios[order] = mine
	return cloneBIOS(*g), true, nil
}

func (m *Memory) CloseProvisionBIOS(_ context.Context, order int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if b, ok := m.provision.bios[order]; ok && b.ClosedAt == nil {
		b.ClosedAt = &at
		m.provision.bios[order] = b
	}
	return nil
}
