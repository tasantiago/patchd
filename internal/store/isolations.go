package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/texto"
)

// Como um isolamento terminou.
const (
	IsolationReleased = "liberado"  // a TI devolveu a máquina à rede
	IsolationExpired  = "prazo"     // o prazo acabou, e o agente a soltou
	IsolationLocal    = "local"     // desfeito no próprio computador, sem a TI pedir
	IsolationFailed   = "falhou"    // o agente não isolou, ou desfez porque perdeu o servidor
	IsolationCanceled = "cancelado" // a TI desistiu antes de a máquina receber o pedido
)

// MaxIsolationReason: o motivo, em caracteres.
const MaxIsolationReason = 500

// isolationSlack: a máquina se solta por conta própria no prazo; o contato que conta isso pode ter
// saído um pouco antes, pelo relógio do servidor.
const isolationSlack = 2 * time.Minute

// Isolation é um computador isolado da rede (migração 0122, docs/isolar.md). Um aberto por máquina.
type Isolation struct {
	ID          int64
	MachineID   string
	Reason      string
	RequestedAt time.Time
	RequestedBy string // vazio: a máquina informou, e o servidor não sabia
	JobID       int64
	Until       time.Time
	SeenAt      *time.Time // quando o agente confirmou; nil: ainda não
	Proven      bool       // e a conexão de teste foi recusada pela máquina
	ReleaseAt   *time.Time // a volta foi pedida
	ReleaseBy   string
	EndedAt     *time.Time
	EndedHow    string
	Detail      string
}

// IsolationReport: o que a máquina disse no check-in.
type IsolationReport struct {
	JobID        int64
	Since, Until time.Time
	Proven       bool
	Bait         bool // ninguém pediu: a isca isolou (docs/isca.md)
}

// IsolationFilter: MachineID vazio, todas; Open, só os em curso; Since, os que mudaram desde então.
type IsolationFilter struct {
	MachineID string
	Open      bool
	Since     time.Time
	Limit     int
}

// SaveIsolation guarda o pedido. Com um isolamento aberto na máquina, prorroga: valem o job, o prazo,
// o motivo e o autor novos. ok falso: a máquina não está no parque.
func (p *Postgres) SaveIsolation(ctx context.Context, i Isolation) (id int64, ok bool, err error) {
	texto.CleanAll(&i)
	err = p.pool.QueryRow(ctx, `
		INSERT INTO machine_isolations (machine_id, reason, requested_at, requested_by, job_id, until)
		SELECT id, $2, $3, $4, $5, $6 FROM machines WHERE id = $1 AND retired_at IS NULL
		ON CONFLICT (machine_id) WHERE ended_at IS NULL DO UPDATE
		SET reason = $2, requested_at = $3, requested_by = $4, job_id = $5, until = $6, release_at = NULL, release_by = '', detail = ''
		RETURNING id`, i.MachineID, i.Reason, i.RequestedAt, i.RequestedBy, i.JobID, i.Until).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// ReportIsolation guarda o que a máquina disse. nil: ela não está isolada; o isolamento que ela já
// tinha confirmado termina, e o que venceu sem chegar a ela também.
func (p *Postgres) ReportIsolation(ctx context.Context, machineID string, r *IsolationReport, at time.Time) error {
	if r == nil {
		_, err := p.pool.Exec(ctx, `
			UPDATE machine_isolations SET ended_at = $2,
			  ended_how = CASE WHEN seen_at IS NULL THEN 'falhou' WHEN release_at IS NOT NULL THEN 'liberado' WHEN until <= $3 THEN 'prazo' ELSE 'local' END,
			  detail = CASE WHEN seen_at IS NULL THEN $4 ELSE detail END
			WHERE machine_id = $1 AND ended_at IS NULL AND (seen_at IS NOT NULL OR until <= $2)`,
			machineID, at, at.Add(isolationSlack), isolationNeverSeen)
		return err
	}
	t, err := p.pool.Exec(ctx, `
		UPDATE machine_isolations SET seen_at = coalesce(seen_at, $2), until = $3, proven = $4
		WHERE machine_id = $1 AND ended_at IS NULL AND (seen_at IS NULL OR until <> $3 OR proven <> $4) AND ($5 >= job_id OR seen_at IS NOT NULL)`,
		machineID, at, r.Until, r.Proven, r.JobID)
	if err != nil || t.RowsAffected() > 0 {
		return err
	}
	by, reason, detail := r.origin()
	// Isolada, e o servidor não sabe (o banco voltou de uma cópia, ou o pedido terminou em falha):
	// sem a linha, não haveria como devolvê-la à rede pelo painel.
	_, err = p.pool.Exec(ctx, `
		INSERT INTO machine_isolations (machine_id, requested_at, requested_by, job_id, until, seen_at, proven, detail, reason)
		SELECT id, $2, $8, $3, $4, $5, $6, $7, $9 FROM machines WHERE id = $1
		ON CONFLICT (machine_id) WHERE ended_at IS NULL DO NOTHING`, machineID, r.Since, r.JobID, r.Until, at, r.Proven, detail, by, reason)
	return err
}

// IsolationByBait: o autor do isolamento que o agente fez sozinho.
const IsolationByBait = "isca (automático)"

func (r IsolationReport) origin() (by, reason, detail string) {
	if r.Bait {
		return IsolationByBait, "Um programa mexeu nas iscas contra sequestro de arquivos.", ""
	}
	return "", "", isolationUnknown
}

const (
	isolationNeverSeen = "o computador não apareceu dentro do prazo"
	isolationUnknown   = "o computador informou que está isolado, e este servidor não tinha o pedido"
)

// ReleaseIsolation marca a volta pedida. ok: havia um isolamento em curso.
func (p *Postgres) ReleaseIsolation(ctx context.Context, machineID, by string, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE machine_isolations SET release_at = $2, release_by = $3 WHERE machine_id = $1 AND ended_at IS NULL`,
		machineID, at, texto.Clean(by))
	return t.RowsAffected() > 0, err
}

// EndIsolation encerra o isolamento em curso daquele job, sem esperar a máquina. unseen: só se ela
// ainda não o confirmou.
func (p *Postgres) EndIsolation(ctx context.Context, machineID string, jobID int64, how, detail string, unseen bool, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `
		UPDATE machine_isolations SET ended_at = $3, ended_how = $4, detail = $5
		WHERE machine_id = $1 AND ended_at IS NULL AND job_id = $2 AND (NOT $6 OR seen_at IS NULL)`, machineID, jobID, at, how, texto.Clean(detail), unseen)
	return t.RowsAffected() > 0, err
}

// Isolations: os em curso antes, do mais novo para o mais antigo.
func (p *Postgres) Isolations(ctx context.Context, f IsolationFilter) ([]Isolation, error) {
	var since *time.Time
	if !f.Since.IsZero() {
		since = &f.Since
	}
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, reason, requested_at, requested_by, job_id, until, seen_at, proven, release_at, release_by, ended_at, ended_how, detail
		FROM machine_isolations
		WHERE ($1 = '' OR machine_id = $1) AND (NOT $2 OR ended_at IS NULL) AND ($3::timestamptz IS NULL OR seen_at >= $3 OR ended_at >= $3)
		ORDER BY (ended_at IS NULL) DESC, id DESC LIMIT $4`, f.MachineID, f.Open, since, limitOr(f.Limit, 500))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (i Isolation, err error) {
		err = r.Scan(&i.ID, &i.MachineID, &i.Reason, &i.RequestedAt, &i.RequestedBy, &i.JobID, &i.Until, &i.SeenAt, &i.Proven, &i.ReleaseAt, &i.ReleaseBy,
			&i.EndedAt, &i.EndedHow, &i.Detail)
		i.RequestedAt, i.Until = i.RequestedAt.UTC(), i.Until.UTC()
		i.SeenAt, i.ReleaseAt, i.EndedAt = utc(i.SeenAt), utc(i.ReleaseAt), utc(i.EndedAt)
		return i, err
	})
}

// mergeIsolations: na mescla, os isolamentos seguem com o equipamento. Com os dois registros
// isolados, fica o do destino.
func mergeIsolations(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string, at time.Time) error {
	if _, err := tx.Exec(ctx, `
		UPDATE machine_isolations SET ended_at = $3, ended_how = 'cancelado', detail = $4
		WHERE machine_id = $1 AND ended_at IS NULL AND EXISTS (SELECT 1 FROM machine_isolations o WHERE o.machine_id = $2 AND o.ended_at IS NULL)`,
		source, target, at, mergedIsolation); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE machine_isolations SET machine_id = $2 WHERE machine_id = $1`, source, target)
	return err
}

const mergedIsolation = "registro incorporado a outro que já estava isolado"

// --- Memória --------------------------------------------------------------------------------

// openIsolation: a posição do isolamento em curso (-1: nenhum), com a trava já pega.
func (m *Memory) openIsolation(machineID string) int {
	return slices.IndexFunc(m.isolations, func(i Isolation) bool { return i.MachineID == machineID && i.EndedAt == nil })
}

func (m *Memory) SaveIsolation(_ context.Context, i Isolation) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.machines[i.MachineID]
	if mm == nil || !mm.retiredAt.IsZero() {
		return 0, false, nil
	}
	texto.CleanAll(&i)
	if k := m.openIsolation(i.MachineID); k >= 0 {
		c := &m.isolations[k]
		c.Reason, c.RequestedAt, c.RequestedBy, c.JobID, c.Until = i.Reason, i.RequestedAt.UTC(), i.RequestedBy, i.JobID, i.Until.UTC()
		c.ReleaseAt, c.ReleaseBy, c.Detail = nil, "", ""
		return c.ID, true, nil
	}
	i = Isolation{ID: int64(len(m.isolations) + 1), MachineID: i.MachineID, Reason: i.Reason, RequestedAt: i.RequestedAt.UTC(),
		RequestedBy: i.RequestedBy, JobID: i.JobID, Until: i.Until.UTC()}
	m.isolations = append(m.isolations, i)
	return i.ID, true, nil
}

func (m *Memory) ReportIsolation(_ context.Context, machineID string, r *IsolationReport, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	at = at.UTC()
	k := m.openIsolation(machineID)
	if r == nil {
		if k < 0 {
			return nil
		}
		c := &m.isolations[k]
		switch {
		case c.SeenAt == nil && c.Until.After(at):
			return nil
		case c.SeenAt == nil:
			c.EndedHow, c.Detail = IsolationFailed, isolationNeverSeen
		case c.ReleaseAt != nil:
			c.EndedHow = IsolationReleased
		case !c.Until.After(at.Add(isolationSlack)):
			c.EndedHow = IsolationExpired
		default:
			c.EndedHow = IsolationLocal
		}
		c.EndedAt = &at
		return nil
	}
	if k < 0 {
		if m.machines[machineID] != nil {
			by, reason, detail := r.origin()
			m.isolations = append(m.isolations, Isolation{ID: int64(len(m.isolations) + 1), MachineID: machineID, RequestedAt: r.Since.UTC(), RequestedBy: by, Reason: reason,
				JobID: r.JobID, Until: r.Until.UTC(), SeenAt: &at, Proven: r.Proven, Detail: detail})
		}
		return nil
	}
	c := &m.isolations[k]
	if c.SeenAt == nil {
		if r.JobID < c.JobID {
			return nil
		}
		c.SeenAt = &at
	}
	c.Until, c.Proven = r.Until.UTC(), r.Proven
	return nil
}

func (m *Memory) ReleaseIsolation(_ context.Context, machineID, by string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.openIsolation(machineID)
	if k < 0 {
		return false, nil
	}
	at = at.UTC()
	m.isolations[k].ReleaseAt, m.isolations[k].ReleaseBy = &at, texto.Clean(by)
	return true, nil
}

func (m *Memory) EndIsolation(_ context.Context, machineID string, jobID int64, how, detail string, unseen bool, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := m.openIsolation(machineID)
	if k < 0 || m.isolations[k].JobID != jobID || unseen && m.isolations[k].SeenAt != nil {
		return false, nil
	}
	at = at.UTC()
	m.isolations[k].EndedAt, m.isolations[k].EndedHow, m.isolations[k].Detail = &at, how, texto.Clean(detail)
	return true, nil
}

func (m *Memory) Isolations(_ context.Context, f IsolationFilter) ([]Isolation, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []Isolation{}
	for _, open := range []bool{true, false} {
		for _, i := range slices.Backward(m.isolations) {
			if (i.EndedAt == nil) != open || f.Open && !open || f.MachineID != "" && i.MachineID != f.MachineID {
				continue
			}
			if !f.Since.IsZero() && (i.SeenAt == nil || i.SeenAt.Before(f.Since)) && (i.EndedAt == nil || i.EndedAt.Before(f.Since)) {
				continue
			}
			out = append(out, i)
		}
	}
	return out[:min(len(out), limitOr(f.Limit, 500))], nil
}

func (m *Memory) mergeIsolations(source, target string, at time.Time) {
	if k := m.openIsolation(source); k >= 0 && m.openIsolation(target) >= 0 {
		at = at.UTC()
		c := &m.isolations[k]
		c.EndedAt, c.EndedHow, c.Detail = &at, IsolationCanceled, mergedIsolation
	}
	for k := range m.isolations {
		if m.isolations[k].MachineID == source {
			m.isolations[k].MachineID = target
		}
	}
}
