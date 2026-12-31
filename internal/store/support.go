package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// SupportIncident é uma vez em que alguém mexeu na conta de suporte de um computador por fora do patchd (migração 0178, docs/admin-local.md).
type SupportIncident struct {
	ID        int64
	MachineID string
	Account   string
	Problems  []string // protocol.Support*
	At        time.Time
	Tries     int // consertos pedidos
	TriedAt   *time.Time
	Failure   string // por que o último conserto não deu
	Held      bool   // repetiu demais: o patchd parou de consertar
	ClosedAt  *time.Time
	Fixed     bool // fechada por uma troca de senha do patchd; senão, a conta voltou sozinha ao que era
}

// supportTexts: cada mudança, como se diz.
var supportTexts = map[string]string{
	protocol.SupportGone:     "a conta foi apagada ou refeita",
	protocol.SupportPassword: "a senha foi mudada",
	protocol.SupportLocked:   "a conta foi bloqueada",
	protocol.SupportNoSudo:   "a conta perdeu o sudo",
}

// SupportText: "a senha foi mudada e a conta perdeu o sudo".
func SupportText(problems []string) string {
	var l []string
	for _, p := range problems {
		if t := supportTexts[p]; t != "" {
			l = append(l, t)
		}
	}
	if len(l) < 2 {
		return strings.Join(l, "")
	}
	return strings.Join(l[:len(l)-1], ", ") + " e " + l[len(l)-1]
}

// SupportIncidentFilter: MachineID vazio, todos os do parque; Since zero, desde sempre.
type SupportIncidentFilter struct {
	MachineID string
	Since     time.Time
	Open      bool
	Limit     int
}

const supportIncidentColumns = `c.id, c.machine_id, c.account, c.problems, c.at, c.tries, c.tried_at, c.failure, c.held, c.closed_at, c.fixed`

// OpenSupportIncident anota que mexeram na conta. ok falso: já havia uma aberta neste computador.
func (p *Postgres) OpenSupportIncident(ctx context.Context, i SupportIncident) (ok bool, err error) {
	t, err := p.pool.Exec(ctx, `INSERT INTO support_incidents (machine_id, account, problems, at) VALUES ($1, $2, $3, $4) ON CONFLICT (machine_id) WHERE closed_at IS NULL DO NOTHING`,
		i.MachineID, i.Account, i.Problems, i.At)
	if err != nil {
		return false, err
	}
	_, err = p.pool.Exec(ctx, `DELETE FROM support_incidents WHERE machine_id = $1 AND at < $2`, i.MachineID, i.At.Add(-keepPostureEvents))
	return t.RowsAffected() > 0, err
}

// UpdateSupportIncident grava o andamento de uma que continua aberta.
func (p *Postgres) UpdateSupportIncident(ctx context.Context, i SupportIncident) error {
	_, err := p.pool.Exec(ctx, `UPDATE support_incidents SET problems = $2, tries = $3, tried_at = $4, failure = $5, held = $6, closed_at = $7, fixed = $8 WHERE id = $1 AND closed_at IS NULL`,
		i.ID, i.Problems, i.Tries, i.TriedAt, texto.Clean(i.Failure), i.Held, i.ClosedAt, i.Fixed)
	return err
}

// SupportIncidents lista, da mais nova para a mais antiga. Sem MachineID, os aposentados ficam de fora.
func (p *Postgres) SupportIncidents(ctx context.Context, f SupportIncidentFilter) ([]SupportIncident, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT `+supportIncidentColumns+` FROM support_incidents c JOIN machines m ON m.id = c.machine_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR c.machine_id = $1) AND c.at >= $2 AND (c.closed_at IS NULL OR NOT $3)
		ORDER BY c.id DESC LIMIT $4`, f.MachineID, f.Since, f.Open, limitOr(f.Limit, 100))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (i SupportIncident, err error) {
		err = r.Scan(&i.ID, &i.MachineID, &i.Account, &i.Problems, &i.At, &i.Tries, &i.TriedAt, &i.Failure, &i.Held, &i.ClosedAt, &i.Fixed)
		i.At, i.TriedAt, i.ClosedAt = i.At.UTC(), utc(i.TriedAt), utc(i.ClosedAt)
		return i, err
	})
}

// SupportUnwatched: os computadores cujo agente sabe conferir a conta de suporte, e ainda não a confere: a senha foi posta por um agente
// anterior, ou em outra conta.
func (p *Postgres) SupportUnwatched(ctx context.Context, account string) ([]string, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id FROM machines WHERE retired_at IS NULL AND $1 = ANY(capabilities) AND coalesce(state->'support'->>'account', '') <> $2 ORDER BY id COLLATE "C"`,
		protocol.CapabilitySupportWatch, account)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// mergeSupport: na mescla, o histórico segue com o equipamento; a aberta do registro incorporado se fecha, que o atual conta a dele.
func mergeSupport(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string, at time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE support_incidents SET closed_at = $2 WHERE machine_id = $1 AND closed_at IS NULL`, source, at); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE support_incidents SET machine_id = $2 WHERE machine_id = $1`, source, target)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) OpenSupportIncident(_ context.Context, i SupportIncident) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.support, func(x SupportIncident) bool { return x.MachineID == i.MachineID && x.ClosedAt == nil }) {
		return false, nil
	}
	m.support = append(m.support, SupportIncident{ID: int64(len(m.support) + 1), MachineID: i.MachineID, Account: i.Account, Problems: slices.Clone(i.Problems), At: i.At.UTC()})
	return true, nil
}

func (m *Memory) UpdateSupportIncident(_ context.Context, i SupportIncident) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if i.ID < 1 || i.ID > int64(len(m.support)) || m.support[i.ID-1].ClosedAt != nil {
		return nil
	}
	x := &m.support[i.ID-1]
	x.Problems, x.Tries, x.TriedAt, x.Failure, x.Held, x.ClosedAt, x.Fixed = slices.Clone(i.Problems), i.Tries, utc(i.TriedAt), texto.Clean(i.Failure), i.Held, utc(i.ClosedAt), i.Fixed
	return nil
}

func (m *Memory) SupportIncidents(_ context.Context, f SupportIncidentFilter) ([]SupportIncident, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []SupportIncident{}
	for _, i := range slices.Backward(m.support) {
		mm := m.machines[i.MachineID]
		if f.MachineID != "" && i.MachineID != f.MachineID || f.MachineID == "" && (mm == nil || !mm.retiredAt.IsZero()) || i.At.Before(f.Since) ||
			f.Open && i.ClosedAt != nil || len(out) == limitOr(f.Limit, 100) {
			continue
		}
		i.Problems = slices.Clone(i.Problems)
		out = append(out, i)
	}
	return out, nil
}

func (m *Memory) SupportUnwatched(_ context.Context, account string) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []string
	for id, mm := range m.machines {
		if mm.retiredAt.IsZero() && slices.Contains(mm.capabilities, protocol.CapabilitySupportWatch) &&
			(mm.state == nil || mm.state.Support == nil || mm.state.Support.Account != account) {
			out = append(out, id)
		}
	}
	slices.SortFunc(out, strings.Compare)
	return out, nil
}

func (m *Memory) mergeSupport(source, target string, at time.Time) {
	for i := range m.support {
		x := &m.support[i]
		if x.MachineID != source {
			continue
		}
		if x.ClosedAt == nil {
			x.ClosedAt = utc(&at)
		}
		x.MachineID = target
	}
}
