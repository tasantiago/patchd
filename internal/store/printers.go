package store

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Printer é uma impressora que a Central oferece (migração 0121, docs/impressoras.md). Path: protocol.SelfServicePrinter.
type Printer struct {
	ID                                int64
	Name, Path, Building, Floor, Note string
	UpdatedAt                         time.Time
	UpdatedBy                         string
}

// ErrPrintersFull: o cadastro passou do limite.
var ErrPrintersFull = errors.New("há impressoras demais no cadastro")

// Printers: todas, por prédio, andar e nome.
func (p *Postgres) Printers(ctx context.Context) ([]Printer, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, name, path, building, floor, note, updated_at, updated_by FROM printers
		ORDER BY lower(building), lower(floor), lower(name), id LIMIT $1`, protocol.MaxPrinters)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x Printer, err error) {
		err = r.Scan(&x.ID, &x.Name, &x.Path, &x.Building, &x.Floor, &x.Note, &x.UpdatedAt, &x.UpdatedBy)
		x.UpdatedAt = x.UpdatedAt.UTC()
		return x, err
	})
}

// PrinterCount: quantas servem a um computador desse sistema (a loja de cada máquina pergunta).
func (p *Postgres) PrinterCount(ctx context.Context, goos string) (n int, err error) {
	err = p.pool.QueryRow(ctx, `SELECT count(*) FROM printers WHERE (path ILIKE 'ipp%') = $1`, goos == "linux").Scan(&n)
	return n, err
}

// SavePrinters grava a lista inteira, ou nada. O caminho que já existe é atualizado.
func (p *Postgres) SavePrinters(ctx context.Context, list []Printer) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, x := range list {
		texto.CleanAll(&x)
		if _, err := tx.Exec(ctx, `
			INSERT INTO printers (name, path, building, floor, note, updated_at, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $7)
			ON CONFLICT (lower(path)) DO UPDATE SET name = $1, path = $2, building = $3, floor = $4, note = $5, updated_at = $6, updated_by = $7`,
			x.Name, x.Path, x.Building, x.Floor, x.Note, x.UpdatedAt, x.UpdatedBy); err != nil {
			return err
		}
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM printers`).Scan(&n); err != nil {
		return err
	}
	if n > protocol.MaxPrinters {
		return ErrPrintersFull
	}
	return tx.Commit(ctx)
}

// DeletePrinter tira a impressora do cadastro (das contas que já a têm, ela não sai).
func (p *Postgres) DeletePrinter(ctx context.Context, id int64) (bool, error) {
	t, err := p.pool.Exec(ctx, `DELETE FROM printers WHERE id = $1`, id)
	return t.RowsAffected() > 0, err
}

type memPrinters struct {
	list []Printer
	seq  int64
}

func (m *Memory) Printers(context.Context) ([]Printer, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]Printer{}, m.printers.list...)
	slices.SortStableFunc(out, func(a, b Printer) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Building), strings.ToLower(b.Building)), strings.Compare(strings.ToLower(a.Floor), strings.ToLower(b.Floor)),
			strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (m *Memory) PrinterCount(_ context.Context, goos string) (n int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range m.printers.list {
		if strings.HasPrefix(strings.ToLower(x.Path), "ipp") == (goos == "linux") {
			n++
		}
	}
	return n, nil
}

func (m *Memory) SavePrinters(_ context.Context, list []Printer) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	next, seq := slices.Clone(m.printers.list), m.printers.seq
	for _, x := range list {
		texto.CleanAll(&x)
		x.UpdatedAt = x.UpdatedAt.UTC()
		if i := slices.IndexFunc(next, func(o Printer) bool { return strings.EqualFold(o.Path, x.Path) }); i >= 0 {
			x.ID = next[i].ID
			next[i] = x
			continue
		}
		seq++
		x.ID = seq
		next = append(next, x)
	}
	if len(next) > protocol.MaxPrinters {
		return ErrPrintersFull
	}
	m.printers.list, m.printers.seq = next, seq
	return nil
}

func (m *Memory) DeletePrinter(_ context.Context, id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.printers.list)
	m.printers.list = slices.DeleteFunc(m.printers.list, func(x Printer) bool { return x.ID == id })
	return len(m.printers.list) < n, nil
}
