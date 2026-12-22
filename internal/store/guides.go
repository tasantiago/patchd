package store

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os guias "Como fazer" (migração 0119, docs/como-fazer.md).

// Erros para a tela.
var (
	ErrGuideExists = errors.New("já há um guia com esse título")
	ErrGuideGone   = errors.New("o guia não existe mais")
	ErrGuidesFull  = errors.New("já há guias demais: apague os que ninguém usa")
)

// guideVoter: o resumo da conta, para o voto contar uma vez sem dizer de quem é.
func guideVoter(account string) string {
	s := sha256.Sum256([]byte("guia\n" + strings.ToLower(account)))
	return hex.EncodeToString(s[:])
}

// HelpGuides: todos os guias, pelo título, com os votos.
func (p *Postgres) HelpGuides(ctx context.Context) ([]helpdesk.Guide, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT g.id, g.title, g.body, g.category, g.updated_at, g.updated_by, count(v.voter) FILTER (WHERE v.helped), count(v.voter) FILTER (WHERE NOT v.helped)
		FROM help_guides g LEFT JOIN help_guide_votes v ON v.guide_id = g.id
		GROUP BY g.id ORDER BY lower(g.title), g.id LIMIT $1`, protocol.MaxGuides)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (g helpdesk.Guide, err error) {
		err = r.Scan(&g.ID, &g.Title, &g.Text, &g.Category, &g.UpdatedAt, &g.By, &g.Helped, &g.Failed)
		g.UpdatedAt = g.UpdatedAt.UTC()
		return g, err
	})
}

// HelpGuideCount: quantos guias há (a loja de cada máquina pergunta: não lê os textos).
func (p *Postgres) HelpGuideCount(ctx context.Context) (n int, err error) {
	err = p.pool.QueryRow(ctx, `SELECT count(*) FROM help_guides`).Scan(&n)
	return n, err
}

func (m *Memory) HelpGuideCount(context.Context) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.guides.list), nil
}

// SaveHelpGuide grava o guia: novo com ID 0, ou a mudança do que existe. Os votos do texto antigo
// saem quando o texto muda.
func (p *Postgres) SaveHelpGuide(ctx context.Context, g helpdesk.Guide) (id int64, err error) {
	texto.CleanAll(&g)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if g.ID == 0 {
		err = tx.QueryRow(ctx, `
			INSERT INTO help_guides (title, body, category, updated_at, updated_by)
			SELECT $1, $2, $3, $4, $5 WHERE (SELECT count(*) FROM help_guides) < $6 RETURNING id`, g.Title, g.Text, g.Category, g.UpdatedAt, g.By, protocol.MaxGuides).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrGuidesFull
		}
	} else {
		var old string
		if err = tx.QueryRow(ctx, `SELECT body FROM help_guides WHERE id = $1 FOR UPDATE`, g.ID).Scan(&old); errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrGuideGone
		} else if err != nil {
			return 0, err
		}
		if id = g.ID; old != g.Text {
			if _, err = tx.Exec(ctx, `DELETE FROM help_guide_votes WHERE guide_id = $1`, id); err != nil {
				return 0, err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE help_guides SET title = $2, body = $3, category = $4, updated_at = $5, updated_by = $6 WHERE id = $1`,
			id, g.Title, g.Text, g.Category, g.UpdatedAt, g.By)
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == pgUniqueViolation {
		return 0, ErrGuideExists
	}
	if err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// DeleteHelpGuide apaga o guia e os votos dele.
func (p *Postgres) DeleteHelpGuide(ctx context.Context, id int64) (bool, error) {
	t, err := p.pool.Exec(ctx, `DELETE FROM help_guides WHERE id = $1`, id)
	return t.RowsAffected() > 0, err
}

// VoteHelpGuide grava o voto da conta (o segundo troca o primeiro). ok=false: o guia não existe.
func (p *Postgres) VoteHelpGuide(ctx context.Context, id int64, account string, helped bool, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `
		INSERT INTO help_guide_votes (guide_id, voter, helped, at) SELECT id, $2, $3, $4 FROM help_guides WHERE id = $1
		ON CONFLICT (guide_id, voter) DO UPDATE SET helped = $3, at = $4`, id, guideVoter(account), helped, at)
	return t.RowsAffected() > 0, err
}

// HelpGuideVotes: o que a conta já votou.
func (p *Postgres) HelpGuideVotes(ctx context.Context, account string) (map[int64]bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT guide_id, helped FROM help_guide_votes WHERE voter = $1`, guideVoter(account))
	if err != nil {
		return nil, err
	}
	out := map[int64]bool{}
	var id int64
	var helped bool
	_, err = pgx.ForEachRow(rows, []any{&id, &helped}, func() error { out[id] = helped; return nil })
	return out, err
}

type memGuides struct {
	list  []helpdesk.Guide
	seq   int64
	votes map[int64]map[string]bool
}

func (m *Memory) HelpGuides(context.Context) ([]helpdesk.Guide, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]helpdesk.Guide{}, m.guides.list...)
	for i := range out {
		for _, ok := range m.guides.votes[out[i].ID] {
			if ok {
				out[i].Helped++
			} else {
				out[i].Failed++
			}
		}
	}
	slices.SortFunc(out, func(a, b helpdesk.Guide) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (m *Memory) SaveHelpGuide(_ context.Context, g helpdesk.Guide) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&g)
	g.UpdatedAt = g.UpdatedAt.UTC()
	if slices.ContainsFunc(m.guides.list, func(o helpdesk.Guide) bool { return o.ID != g.ID && strings.EqualFold(o.Title, g.Title) }) {
		return 0, ErrGuideExists
	}
	if g.ID == 0 {
		if len(m.guides.list) >= protocol.MaxGuides {
			return 0, ErrGuidesFull
		}
		m.guides.seq++
		g.ID = m.guides.seq
		m.guides.list = append(m.guides.list, g)
		return g.ID, nil
	}
	i := slices.IndexFunc(m.guides.list, func(o helpdesk.Guide) bool { return o.ID == g.ID })
	if i < 0 {
		return 0, ErrGuideGone
	}
	if m.guides.list[i].Text != g.Text {
		delete(m.guides.votes, g.ID)
	}
	m.guides.list[i] = g
	return g.ID, nil
}

func (m *Memory) DeleteHelpGuide(_ context.Context, id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.guides.list)
	m.guides.list = slices.DeleteFunc(m.guides.list, func(g helpdesk.Guide) bool { return g.ID == id })
	delete(m.guides.votes, id)
	return len(m.guides.list) < n, nil
}

func (m *Memory) VoteHelpGuide(_ context.Context, id int64, account string, helped bool, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.ContainsFunc(m.guides.list, func(g helpdesk.Guide) bool { return g.ID == id }) {
		return false, nil
	}
	if m.guides.votes == nil {
		m.guides.votes = map[int64]map[string]bool{}
	}
	if m.guides.votes[id] == nil {
		m.guides.votes[id] = map[string]bool{}
	}
	m.guides.votes[id][guideVoter(account)] = helped
	return true, nil
}

func (m *Memory) HelpGuideVotes(_ context.Context, account string) (map[int64]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[int64]bool{}
	for id, v := range m.guides.votes {
		if h, ok := v[guideVoter(account)]; ok {
			out[id] = h
		}
	}
	return out, nil
}
