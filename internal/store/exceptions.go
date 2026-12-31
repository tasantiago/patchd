package store

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/texto"
)

// Os tipos de exceção.
const (
	ExceptionScreen = "tela" // a Tela remota abre sem perguntar, com a conta de Account logada
	ExceptionBIOS   = "bios" // fora do controle da BIOS
)

// MachineException: o que vale diferente num computador, por decisão de um administrador (docs/excecoes.md).
type MachineException struct {
	ID        int64
	Kind      string
	MachineID string
	Account   string
	Reason    string
	By        string
	At        time.Time
	Until     *time.Time // nil: sem prazo
	EndedAt   *time.Time
	EndedBy   string
	EndReason string
	Uses      int
	UsedAt    *time.Time
	UsedBy    string
}

// Live: vale agora.
func (x MachineException) Live(now time.Time) bool {
	return x.EndedAt == nil && (x.Until == nil || x.Until.After(now))
}

// ExceptionFilter: vazio é tudo.
type ExceptionFilter struct {
	Kind, MachineID string
	Open            bool // só as que ninguém encerrou; a vencida ainda conta (Live diz)
	Limit           int  // 0: 100
}

const exceptionColumns = `x.id, x.kind, x.machine_id, x.account, x.reason, x.created_by, x.created_at, x.until, x.ended_at, x.ended_by, x.end_reason, x.uses, x.last_used_at, x.last_used_by`

// GrantException grava a exceção. A que estava aberta, do mesmo tipo e computador, é encerrada por ela.
func (p *Postgres) GrantException(ctx context.Context, x MachineException) (id int64, err error) {
	err = pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `SELECT 1 FROM machines WHERE id = $1 FOR UPDATE`, x.MachineID); err != nil { // duas ao mesmo tempo: uma espera a outra
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE machine_exceptions SET ended_at = $3, ended_by = $4, end_reason = 'trocada por outra' WHERE kind = $1 AND machine_id = $2 AND ended_at IS NULL`,
			x.Kind, x.MachineID, x.At, x.By); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `INSERT INTO machine_exceptions (kind, machine_id, account, reason, created_by, created_at, until) VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id`,
			x.Kind, x.MachineID, texto.Clean(x.Account), texto.Clean(x.Reason), x.By, x.At, x.Until).Scan(&id)
	})
	return id, err
}

// EndException encerra. ok falso: não existe, ou já tinha terminado.
func (p *Postgres) EndException(ctx context.Context, id int64, by, reason string, at time.Time) (ok bool, err error) {
	t, err := p.pool.Exec(ctx, `UPDATE machine_exceptions SET ended_at = $2, ended_by = $3, end_reason = $4 WHERE id = $1 AND ended_at IS NULL`, id, at, by, texto.Clean(reason))
	return t.RowsAffected() > 0, err
}

// UseException conta um uso.
func (p *Postgres) UseException(ctx context.Context, id int64, by string, at time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE machine_exceptions SET uses = uses + 1, last_used_at = $2, last_used_by = $3 WHERE id = $1`, id, at, by)
	return err
}

// Exceptions lista, da mais nova para a mais antiga. Sem MachineID, os computadores aposentados ficam de fora.
func (p *Postgres) Exceptions(ctx context.Context, f ExceptionFilter) ([]MachineException, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT `+exceptionColumns+` FROM machine_exceptions x JOIN machines m ON m.id = x.machine_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR x.machine_id = $1) AND ($2 = '' OR x.kind = $2) AND (x.ended_at IS NULL OR NOT $3)
		ORDER BY x.id DESC LIMIT $4`, f.MachineID, f.Kind, f.Open, limitOr(f.Limit, 100))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x MachineException, err error) {
		err = r.Scan(&x.ID, &x.Kind, &x.MachineID, &x.Account, &x.Reason, &x.By, &x.At, &x.Until, &x.EndedAt, &x.EndedBy, &x.EndReason, &x.Uses, &x.UsedAt, &x.UsedBy)
		x.At, x.Until, x.EndedAt, x.UsedAt = x.At.UTC(), utc(x.Until), utc(x.EndedAt), utc(x.UsedAt)
		return x, err
	})
}

// exceptionMerged: a exceção foi dada para um registro, e não vale para o outro sem alguém decidir.
const exceptionMerged = "o registro foi juntado a outro"

// mergeExceptions: na mescla, o histórico segue com o equipamento. A da Tela remota termina: quem está na tela pode ser outro. A da BIOS continua, se o outro não tem a dele: um
// servidor reinstalado não volta sozinho para a troca de senha.
func mergeExceptions(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target, by string, at time.Time) error {
	if _, err := tx.Exec(ctx, `UPDATE machine_exceptions SET ended_at = $2, ended_by = $3, end_reason = $4 WHERE machine_id = $1 AND ended_at IS NULL
		AND (kind <> 'bios' OR EXISTS (SELECT 1 FROM machine_exceptions t WHERE t.machine_id = $5 AND t.kind = 'bios' AND t.ended_at IS NULL))`, source, at, by, exceptionMerged, target); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE machine_exceptions SET machine_id = $2 WHERE machine_id = $1`, source, target)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) GrantException(_ context.Context, x MachineException) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.exceptions {
		if o := &m.exceptions[i]; o.Kind == x.Kind && o.MachineID == x.MachineID && o.EndedAt == nil {
			o.EndedAt, o.EndedBy, o.EndReason = utc(&x.At), x.By, "trocada por outra"
		}
	}
	n := MachineException{ID: int64(len(m.exceptions) + 1), Kind: x.Kind, MachineID: x.MachineID, Account: texto.Clean(x.Account), Reason: texto.Clean(x.Reason), By: x.By, At: x.At.UTC(), Until: utc(x.Until)}
	m.exceptions = append(m.exceptions, n)
	return n.ID, nil
}

func (m *Memory) EndException(_ context.Context, id int64, by, reason string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.exceptions)) || m.exceptions[id-1].EndedAt != nil {
		return false, nil
	}
	x := &m.exceptions[id-1]
	x.EndedAt, x.EndedBy, x.EndReason = utc(&at), by, texto.Clean(reason)
	return true, nil
}

func (m *Memory) UseException(_ context.Context, id int64, by string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id >= 1 && id <= int64(len(m.exceptions)) {
		x := &m.exceptions[id-1]
		x.Uses, x.UsedAt, x.UsedBy = x.Uses+1, utc(&at), by
	}
	return nil
}

func (m *Memory) Exceptions(_ context.Context, f ExceptionFilter) ([]MachineException, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []MachineException{}
	for _, x := range slices.Backward(m.exceptions) {
		mm := m.machines[x.MachineID]
		if f.MachineID != "" && x.MachineID != f.MachineID || f.MachineID == "" && (mm == nil || !mm.retiredAt.IsZero()) || f.Kind != "" && x.Kind != f.Kind ||
			f.Open && x.EndedAt != nil || len(out) == limitOr(f.Limit, 100) {
			continue
		}
		out = append(out, x)
	}
	return out, nil
}

func (m *Memory) mergeExceptions(source, target, by string, at time.Time) {
	has := slices.ContainsFunc(m.exceptions, func(x MachineException) bool {
		return x.MachineID == target && x.Kind == ExceptionBIOS && x.EndedAt == nil
	})
	for i := range m.exceptions {
		x := &m.exceptions[i]
		if x.MachineID != source {
			continue
		}
		if x.EndedAt == nil && (x.Kind != ExceptionBIOS || has) {
			x.EndedAt, x.EndedBy, x.EndReason = utc(&at), by, exceptionMerged
		}
		x.MachineID = target
	}
}
