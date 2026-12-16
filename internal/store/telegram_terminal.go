package store

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// Estados do terminal pelo Telegram (migração 0103).
const (
	TGTerminalWaiting = "aguardando" // a pergunta está (ou vai) na tela
	TGTerminalAllowed = "permitido"
	TGTerminalDenied  = "negado" // não, sem resposta, ninguém logado, recusado pelo agente, expirado
	TGTerminalEnded   = "encerrado"
)

// TelegramTerminal: um pedido de terminal pelo robô e a resposta de quem estava na máquina.
type TelegramTerminal struct {
	JobID      int64 // o job terminal-pergunta
	Consent    string
	MachineID  string
	Username   string
	Source     string
	TelegramID int64
	Reason     string
	Until      time.Time
	State      string
	Answer     string // o que o agente disse (quem permitiu, ou por que não)
	SessionID  int64  // a sessão do terminal aberta com o sim (0: nenhuma)
	CreatedAt  time.Time
	DecidedAt  *time.Time
}

// ErrTGTerminalDecided: o pedido já tem resposta.
var ErrTGTerminalDecided = errors.New("o pedido do terminal já foi respondido")

const tgTerminalCols = `job_id, consent, machine_id, username, source, telegram_id, reason, until, state, answer, coalesce(session_id, 0), created_at, decided_at`

func scanTGTerminal(r pgx.CollectableRow) (TelegramTerminal, error) {
	var t TelegramTerminal
	err := r.Scan(&t.JobID, &t.Consent, &t.MachineID, &t.Username, &t.Source, &t.TelegramID, &t.Reason, &t.Until, &t.State, &t.Answer,
		&t.SessionID, &t.CreatedAt, &t.DecidedAt)
	t.Until, t.CreatedAt, t.DecidedAt = t.Until.UTC(), t.CreatedAt.UTC(), utc(t.DecidedAt)
	return t, err
}

// CreateTelegramTerminal grava o pedido, aguardando.
func (p *Postgres) CreateTelegramTerminal(ctx context.Context, t TelegramTerminal) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO telegram_terminals (job_id, consent, machine_id, username, source, telegram_id, reason, until, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, t.JobID, t.Consent, t.MachineID, t.Username, t.Source, t.TelegramID, t.Reason, t.Until, t.CreatedAt)
	return err
}

// TelegramTerminalByJob: o pedido do job terminal-pergunta.
func (p *Postgres) TelegramTerminalByJob(ctx context.Context, jobID int64) (TelegramTerminal, bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+tgTerminalCols+` FROM telegram_terminals WHERE job_id = $1`, jobID)
	if err != nil {
		return TelegramTerminal{}, false, err
	}
	t, err := pgx.CollectOneRow(rows, scanTGTerminal)
	if errors.Is(err, pgx.ErrNoRows) {
		return TelegramTerminal{}, false, nil
	}
	return t, err == nil, err
}

// DecideTelegramTerminal grava a resposta do pedido que ainda aguarda (ErrTGTerminalDecided:
// já respondido).
func (p *Postgres) DecideTelegramTerminal(ctx context.Context, jobID int64, state, answer string, sessionID int64, at time.Time) error {
	var session *int64
	if sessionID != 0 {
		session = &sessionID
	}
	tag, err := p.pool.Exec(ctx, `UPDATE telegram_terminals SET state = $2, answer = $3, session_id = $4, decided_at = $5
		WHERE job_id = $1 AND state = 'aguardando'`, jobID, state, clipRunes(answer, 500), session, at)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrTGTerminalDecided
	}
	return err
}

// ActiveTelegramTerminal: o terminal permitido mais recente deste Telegram, ainda no prazo.
func (p *Postgres) ActiveTelegramTerminal(ctx context.Context, telegramID int64, now time.Time) (TelegramTerminal, bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+tgTerminalCols+` FROM telegram_terminals
		WHERE telegram_id = $1 AND state = 'permitido' AND until > $2 ORDER BY created_at DESC, job_id DESC LIMIT 1`, telegramID, now)
	if err != nil {
		return TelegramTerminal{}, false, err
	}
	t, err := pgx.CollectOneRow(rows, scanTGTerminal)
	if errors.Is(err, pgx.ErrNoRows) {
		return TelegramTerminal{}, false, nil
	}
	return t, err == nil, err
}

// EndTelegramTerminal encerra o terminal permitido (o prazo passa a ser agora).
func (p *Postgres) EndTelegramTerminal(ctx context.Context, jobID int64, at time.Time) (bool, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE telegram_terminals SET state = 'encerrado', until = least(until, $2)
		WHERE job_id = $1 AND state = 'permitido'`, jobID, at)
	return tag.RowsAffected() == 1, err
}

// --- Memória -----------------------------------------------------------------------------

func (m *Memory) CreateTelegramTerminal(_ context.Context, t TelegramTerminal) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.ContainsFunc(m.tgTerminals, func(x TelegramTerminal) bool { return x.JobID == t.JobID || x.Consent == t.Consent }) {
		return errors.New("pedido do terminal repetido")
	}
	t.State, t.Answer, t.SessionID, t.DecidedAt = TGTerminalWaiting, "", 0, nil
	t.Until, t.CreatedAt = t.Until.UTC(), t.CreatedAt.UTC()
	m.tgTerminals = append(m.tgTerminals, t)
	return nil
}

func (m *Memory) TelegramTerminalByJob(_ context.Context, jobID int64) (TelegramTerminal, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.tgTerminals {
		if t.JobID == jobID {
			return t, true, nil
		}
	}
	return TelegramTerminal{}, false, nil
}

func (m *Memory) DecideTelegramTerminal(_ context.Context, jobID int64, state, answer string, sessionID int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tgTerminals {
		t := &m.tgTerminals[i]
		if t.JobID != jobID {
			continue
		}
		if t.State != TGTerminalWaiting {
			return ErrTGTerminalDecided
		}
		d := at.UTC()
		t.State, t.Answer, t.SessionID, t.DecidedAt = state, clipRunes(answer, 500), sessionID, &d
		return nil
	}
	return ErrTGTerminalDecided
}

func (m *Memory) ActiveTelegramTerminal(_ context.Context, telegramID int64, now time.Time) (TelegramTerminal, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []TelegramTerminal
	for _, t := range m.tgTerminals {
		if t.TelegramID == telegramID && t.State == TGTerminalAllowed && t.Until.After(now) {
			out = append(out, t)
		}
	}
	if len(out) == 0 {
		return TelegramTerminal{}, false, nil
	}
	return slices.MaxFunc(out, func(a, b TelegramTerminal) int {
		return cmp.Or(a.CreatedAt.Compare(b.CreatedAt), cmp.Compare(a.JobID, b.JobID))
	}), true, nil
}

func (m *Memory) EndTelegramTerminal(_ context.Context, jobID int64, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.tgTerminals {
		t := &m.tgTerminals[i]
		if t.JobID == jobID && t.State == TGTerminalAllowed {
			t.State = TGTerminalEnded
			if at.Before(t.Until) {
				t.Until = at.UTC()
			}
			return true, nil
		}
	}
	return false, nil
}
