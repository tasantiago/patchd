package store

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/coverage"
	"github.com/tasantiago/patchd/internal/texto"
)

// CoverageList é a lista contra a qual o parque é conferido (migração 0144, docs/cobertura.md). Uma só.
type CoverageList struct {
	Items    []coverage.Item
	Source   string // o nome do arquivo; vazio: colada
	Columns  string // as colunas usadas, como estavam no arquivo
	Disabled int    // as contas desabilitadas do AD, que ficaram de fora
	By       string
	At       time.Time
}

// SaveCoverageList troca a lista.
func (p *Postgres) SaveCoverageList(ctx context.Context, l CoverageList) error {
	items, err := json.Marshal(l.Items)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `
		INSERT INTO coverage_list (items, source, columns, disabled, uploaded_by, uploaded_at) VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (only_one) DO UPDATE SET items = excluded.items, source = excluded.source, columns = excluded.columns, disabled = excluded.disabled,
			uploaded_by = excluded.uploaded_by, uploaded_at = excluded.uploaded_at`,
		items, texto.Clip(l.Source, 200), texto.Clip(l.Columns, 400), l.Disabled, l.By, l.At)
	return err
}

// CoverageList devolve a lista guardada; false: não há.
func (p *Postgres) CoverageList(ctx context.Context) (l CoverageList, ok bool, err error) {
	var items []byte
	err = p.pool.QueryRow(ctx, `SELECT items, source, columns, disabled, uploaded_by, uploaded_at FROM coverage_list`).
		Scan(&items, &l.Source, &l.Columns, &l.Disabled, &l.By, &l.At)
	if errors.Is(err, pgx.ErrNoRows) {
		return CoverageList{}, false, nil
	}
	if err == nil {
		err = json.Unmarshal(items, &l.Items)
	}
	l.At = l.At.UTC()
	return l, err == nil, err
}

// DeleteCoverageList apaga a lista. false: não havia.
func (p *Postgres) DeleteCoverageList(ctx context.Context) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM coverage_list`)
	return tag.RowsAffected() > 0, err
}

// CoverageExemption é quem não precisa do agente.
type CoverageExemption struct {
	Name   string // como coverage.Pattern o prepara
	Reason string
	By     string
	At     time.Time
}

// MaxCoverageExemptions: quantos nomes dispensados cabem.
const MaxCoverageExemptions = 1000

// SaveCoverageExemption dispensa um nome, ou troca o motivo dele. false: não cabe mais nenhum.
func (p *Postgres) SaveCoverageExemption(ctx context.Context, e CoverageExemption) (bool, error) {
	tag, err := p.pool.Exec(ctx, `
		INSERT INTO coverage_exempt (name, reason, created_by, created_at)
		SELECT $1, $2, $3, $4 WHERE (SELECT count(*) FROM coverage_exempt WHERE name <> $1) < $5
		ON CONFLICT (name) DO UPDATE SET reason = excluded.reason, created_by = excluded.created_by, created_at = excluded.created_at`,
		e.Name, texto.Clip(e.Reason, 200), e.By, e.At, MaxCoverageExemptions)
	return tag.RowsAffected() == 1, err
}

// CoverageExemptions lista os dispensados, por nome.
func (p *Postgres) CoverageExemptions(ctx context.Context) ([]CoverageExemption, error) {
	rows, err := p.pool.Query(ctx, `SELECT name, reason, created_by, created_at FROM coverage_exempt ORDER BY name COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e CoverageExemption, err error) {
		err = r.Scan(&e.Name, &e.Reason, &e.By, &e.At)
		e.At = e.At.UTC()
		return e, err
	})
}

// DeleteCoverageExemption: o nome volta a contar. false: não estava dispensado.
func (p *Postgres) DeleteCoverageExemption(ctx context.Context, name string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM coverage_exempt WHERE name = $1`, name)
	return tag.RowsAffected() > 0, err
}

// SaveCoverageExemption, na memória.
func (m *Memory) SaveCoverageExemption(_ context.Context, e CoverageExemption) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e.Reason = texto.Clip(e.Reason, 200)
	i, found := slices.BinarySearchFunc(m.exempt, e.Name, func(x CoverageExemption, name string) int { return strings.Compare(x.Name, name) })
	switch {
	case found:
		m.exempt[i] = e
	case len(m.exempt) >= MaxCoverageExemptions:
		return false, nil
	default:
		m.exempt = slices.Insert(m.exempt, i, e)
	}
	return true, nil
}

// CoverageExemptions, na memória.
func (m *Memory) CoverageExemptions(context.Context) ([]CoverageExemption, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return slices.Clone(m.exempt), nil
}

// DeleteCoverageExemption, na memória.
func (m *Memory) DeleteCoverageExemption(_ context.Context, name string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.exempt)
	m.exempt = slices.DeleteFunc(m.exempt, func(e CoverageExemption) bool { return e.Name == name })
	return len(m.exempt) < n, nil
}

// SaveCoverageList, na memória.
func (m *Memory) SaveCoverageList(_ context.Context, l CoverageList) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l.Items = slices.Clone(l.Items)
	m.coverage = &l
	return nil
}

// CoverageList, na memória.
func (m *Memory) CoverageList(context.Context) (CoverageList, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.coverage == nil {
		return CoverageList{}, false, nil
	}
	l := *m.coverage
	l.Items = slices.Clone(l.Items)
	return l, true, nil
}

// DeleteCoverageList, na memória.
func (m *Memory) DeleteCoverageList(context.Context) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	had := m.coverage != nil
	m.coverage = nil
	return had, nil
}
