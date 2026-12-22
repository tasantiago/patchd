package store

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/texto"
)

// Os estados de um administrador por tempo limitado.
const (
	TempAdminSent   = "enviado" // o computador ainda não respondeu
	TempAdminActive = "ativo"
	TempAdminEnded  = "encerrado"
	TempAdminFailed = "falhou" // nunca chegou a ser
)

// TempAdmin: alguém que ficou administrador de um computador por um tempo (migração 0129,
// docs/admin-temporario.md).
type TempAdmin struct {
	ID        int64
	MachineID string
	Account   string
	Minutes   int
	Reason    string
	TicketID  int64
	GivenBy   string
	GivenAt   time.Time
	JobID     int64
	State     string
	Since     *time.Time
	Until     *time.Time
	EndedAt   *time.Time
	Result    string
}

// Open: ainda é, ou está para ser.
func (t TempAdmin) Open() bool { return t.State == TempAdminSent || t.State == TempAdminActive }

// TempAdminFilter: MachineID vazio, todas; Open, só os abertos.
type TempAdminFilter struct {
	MachineID string
	Open      bool
	Since     time.Time
	Limit     int
}

// ErrTempAdminOpen: a pessoa já é, ou está para ser, administradora daquele computador.
var ErrTempAdminOpen = errors.New("esta pessoa já é administradora deste computador por tempo limitado")

const tempAdminColumns = `t.id, t.machine_id, t.account, t.minutes, t.reason, t.ticket_id, t.given_by, t.given_at, t.job_id, t.state, t.since, t.until, t.ended_at, t.result`

func scanTempAdmin(r pgx.CollectableRow) (t TempAdmin, err error) {
	err = r.Scan(&t.ID, &t.MachineID, &t.Account, &t.Minutes, &t.Reason, &t.TicketID, &t.GivenBy, &t.GivenAt, &t.JobID, &t.State, &t.Since, &t.Until, &t.EndedAt, &t.Result)
	t.GivenAt, t.Since, t.Until, t.EndedAt = t.GivenAt.UTC(), utc(t.Since), utc(t.Until), utc(t.EndedAt)
	return t, err
}

// CreateTempAdmin guarda o que foi dado, já com o job.
func (p *Postgres) CreateTempAdmin(ctx context.Context, t TempAdmin) (id int64, err error) {
	texto.CleanAll(&t)
	err = p.pool.QueryRow(ctx, `
		INSERT INTO temp_admins (machine_id, account, minutes, reason, ticket_id, given_by, given_at, job_id, state)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, 'enviado')
		ON CONFLICT (machine_id, lower(account)) WHERE state IN ('enviado', 'ativo') DO NOTHING RETURNING id`,
		t.MachineID, t.Account, t.Minutes, t.Reason, t.TicketID, t.GivenBy, t.GivenAt, t.JobID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, ErrTempAdminOpen
	}
	return id, err
}

// TempAdmins: do mais novo para o mais antigo.
func (p *Postgres) TempAdmins(ctx context.Context, f TempAdminFilter) ([]TempAdmin, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT `+tempAdminColumns+` FROM temp_admins t JOIN machines m ON m.id = t.machine_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR t.machine_id = $1) AND (NOT $2 OR t.state IN ('enviado', 'ativo')) AND t.given_at >= $3
		ORDER BY t.id DESC LIMIT $4`, f.MachineID, f.Open, f.Since, limitOr(f.Limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTempAdmin)
}

// UpdateTempAdmin grava a situação (State, Since, Until, EndedAt, Result), se ela ainda é a que se leu.
func (p *Postgres) UpdateTempAdmin(ctx context.Context, t TempAdmin, was string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE temp_admins SET state = $3, since = $4, until = $5, ended_at = $6, result = $7 WHERE id = $1 AND state = $2`,
		t.ID, was, t.State, t.Since, t.Until, t.EndedAt, texto.Clean(t.Result))
	return tag.RowsAffected() > 0, err
}

// mergeTempAdmins: na mescla, o histórico segue com o equipamento; o que estava aberto no registro
// incorporado acaba (o agente de hoje não o conhece).
func mergeTempAdmins(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string, at time.Time) error {
	_, err := tx.Exec(ctx, `
		UPDATE temp_admins SET machine_id = $2, state = CASE WHEN state IN ('enviado', 'ativo') THEN 'encerrado' ELSE state END,
			ended_at = CASE WHEN state IN ('enviado', 'ativo') THEN $3 ELSE ended_at END,
			result = CASE WHEN state IN ('enviado', 'ativo') THEN 'o registro foi incorporado a outro' ELSE result END
		WHERE machine_id = $1`, source, target, at)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) CreateTempAdmin(_ context.Context, t TempAdmin) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&t)
	if slices.ContainsFunc(m.tempAdmins, func(o TempAdmin) bool {
		return o.MachineID == t.MachineID && strings.EqualFold(o.Account, t.Account) && o.Open()
	}) {
		return 0, ErrTempAdminOpen
	}
	t.ID, t.State, t.GivenAt = int64(len(m.tempAdmins)+1), TempAdminSent, t.GivenAt.UTC()
	m.tempAdmins = append(m.tempAdmins, t)
	return t.ID, nil
}

func (m *Memory) TempAdmins(_ context.Context, f TempAdminFilter) ([]TempAdmin, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []TempAdmin{}
	for _, t := range m.tempAdmins {
		mm := m.machines[t.MachineID]
		if f.MachineID == "" && (mm == nil || !mm.retiredAt.IsZero()) || f.MachineID != "" && t.MachineID != f.MachineID || f.Open && !t.Open() || t.GivenAt.Before(f.Since) {
			continue
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b TempAdmin) int { return cmp.Compare(b.ID, a.ID) })
	return out[:min(len(out), limitOr(f.Limit, 200))], nil
}

func (m *Memory) UpdateTempAdmin(_ context.Context, t TempAdmin, was string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tempAdmins {
		if o := &m.tempAdmins[i]; o.ID == t.ID && o.State == was {
			o.State, o.Since, o.Until, o.EndedAt, o.Result = t.State, utc(t.Since), utc(t.Until), utc(t.EndedAt), texto.Clean(t.Result)
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) mergeTempAdmins(source, target string, at time.Time) {
	for i := range m.tempAdmins {
		if t := &m.tempAdmins[i]; t.MachineID == source {
			if t.Open() {
				at := at.UTC()
				t.State, t.EndedAt, t.Result = TempAdminEnded, &at, "o registro foi incorporado a outro"
			}
			t.MachineID = target
		}
	}
}
