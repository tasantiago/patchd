package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/tasantiago/patchd/internal/protocol"
)

// SelfServiceSuggestion é uma sugestão de programa do autoatendimento (protocol.SelfServiceSuggestion).
type SelfServiceSuggestion struct {
	ID         int64
	MachineID  string // a máquina de onde veio (vazio: o registro dela foi apagado)
	Account    string
	Name       string
	Detail     string
	State      string // protocol.SuggestionNew, ...
	CreatedAt  time.Time
	AnsweredAt *time.Time
	AnsweredBy string
	Note       string // a resposta da TI, que o usuário vê
}

// SuggestionFilter: os campos preenchidos valem juntos. Open: só as que esperam a resposta
// final; Account: só as daquela conta (sem diferenciar maiúsculas); MachineID: só as vindas
// daquela máquina. Nenhum: todas.
type SuggestionFilter struct {
	Open      bool
	Account   string
	MachineID string
	Limit     int
}

// ErrSuggestionAnswered: a sugestão já tem a resposta final (incluído ou recusado).
var ErrSuggestionAnswered = errors.New("a sugestão já foi respondida")

const suggestionCols = `id, coalesce(machine_id, ''), account, name, detail, state, created_at, answered_at, answered_by, note`

func scanSuggestion(r pgx.CollectableRow) (SelfServiceSuggestion, error) {
	var s SelfServiceSuggestion
	err := r.Scan(&s.ID, &s.MachineID, &s.Account, &s.Name, &s.Detail, &s.State, &s.CreatedAt, &s.AnsweredAt, &s.AnsweredBy, &s.Note)
	s.CreatedAt, s.AnsweredAt = s.CreatedAt.UTC(), utc(s.AnsweredAt)
	return s, err
}

// CreateSelfServiceSuggestion grava a sugestão nova e devolve o ID.
func (p *Postgres) CreateSelfServiceSuggestion(ctx context.Context, s SelfServiceSuggestion) (int64, error) {
	var machine *string
	if s.MachineID != "" {
		machine = &s.MachineID
	}
	var id int64
	err := p.pool.QueryRow(ctx, `
		INSERT INTO selfservice_suggestions (machine_id, account, name, detail) VALUES ($1, $2, $3, $4) RETURNING id`,
		machine, s.Account, s.Name, s.Detail).Scan(&id)
	return id, err
}

// SelfServiceSuggestions lista as sugestões do filtro, da mais nova para a mais antiga.
func (p *Postgres) SelfServiceSuggestions(ctx context.Context, f SuggestionFilter) ([]SelfServiceSuggestion, error) {
	if f.Limit <= 0 {
		f.Limit = 100
	}
	conds := []string{"true"}
	args := []any{f.Limit}
	if f.Open {
		conds = append(conds, `state IN ('nova', 'avaliando')`)
	}
	if f.Account != "" {
		args = append(args, f.Account)
		conds = append(conds, fmt.Sprintf(`lower(account) = lower($%d)`, len(args)))
	}
	if f.MachineID != "" {
		args = append(args, f.MachineID)
		conds = append(conds, fmt.Sprintf(`machine_id = $%d`, len(args)))
	}
	q := `SELECT ` + suggestionCols + ` FROM selfservice_suggestions WHERE ` + strings.Join(conds, " AND ")
	rows, err := p.pool.Query(ctx, q+` ORDER BY id DESC LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSuggestion)
}

// SelfServiceSuggestionByID devolve a sugestão.
func (p *Postgres) SelfServiceSuggestionByID(ctx context.Context, id int64) (SelfServiceSuggestion, bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+suggestionCols+` FROM selfservice_suggestions WHERE id = $1`, id)
	if err != nil {
		return SelfServiceSuggestion{}, false, err
	}
	s, err := pgx.CollectExactlyOneRow(rows, scanSuggestion)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false, nil
	}
	return s, err == nil, err
}

// AnswerSelfServiceSuggestion grava a resposta da TI numa sugestão que ainda espera a resposta
// final (nova ou avaliando); com a resposta final já dada: ErrSuggestionAnswered (duas pessoas
// respondendo ao mesmo tempo: a primeira resposta final vale).
func (p *Postgres) AnswerSelfServiceSuggestion(ctx context.Context, id int64, state, by, note string, at time.Time) error {
	tag, err := p.pool.Exec(ctx, `
		UPDATE selfservice_suggestions SET state = $2, answered_by = $3, note = $4, answered_at = $5
		WHERE id = $1 AND state IN ('nova', 'avaliando')`, id, state, by, note, at)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrSuggestionAnswered
	}
	return nil
}

// Memória.

func (m *Memory) CreateSelfServiceSuggestion(ctx context.Context, s SelfServiceSuggestion) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.ID = int64(len(m.ssSuggest) + 1)
	s.State, s.CreatedAt = protocol.SuggestionNew, m.now().UTC()
	s.AnsweredAt, s.AnsweredBy, s.Note = nil, "", ""
	m.ssSuggest = append(m.ssSuggest, s)
	return s.ID, nil
}

func (m *Memory) SelfServiceSuggestions(ctx context.Context, f SuggestionFilter) ([]SelfServiceSuggestion, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if f.Limit <= 0 {
		f.Limit = 100
	}
	var out []SelfServiceSuggestion
	for i := len(m.ssSuggest) - 1; i >= 0 && len(out) < f.Limit; i-- {
		s := m.ssSuggest[i]
		switch {
		case f.Open && !protocol.SuggestionOpen(s.State):
		case f.Account != "" && !strings.EqualFold(s.Account, f.Account):
		case f.MachineID != "" && s.MachineID != f.MachineID:
		default:
			out = append(out, s)
		}
	}
	return out, nil
}

func (m *Memory) SelfServiceSuggestionByID(ctx context.Context, id int64) (SelfServiceSuggestion, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if id < 1 || id > int64(len(m.ssSuggest)) {
		return SelfServiceSuggestion{}, false, nil
	}
	return m.ssSuggest[id-1], true, nil
}

func (m *Memory) AnswerSelfServiceSuggestion(ctx context.Context, id int64, state, by, note string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.ssSuggest)) || !protocol.SuggestionOpen(m.ssSuggest[id-1].State) {
		return ErrSuggestionAnswered
	}
	s := &m.ssSuggest[id-1]
	t := at.UTC()
	s.State, s.AnsweredBy, s.Note, s.AnsweredAt = state, by, note, &t
	return nil
}
