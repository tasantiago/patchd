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
	"github.com/tasantiago/patchd/internal/uptime"
)

// System é um sistema da instituição que o servidor confere (migração 0133, docs/sistemas.md).
type System struct {
	ID        int64
	Name      string
	Address   string // como uptime.Parse guarda
	Hint      string // o que fazer enquanto isso, para quem usa
	Shown     bool   // aparece na Central
	Balloon   bool   // e a queda também sai no balão perto do relógio
	CreatedAt time.Time
	UpdatedAt time.Time
	UpdatedBy string
	State     uptime.State
	Maint     *Maintenance // a última marcada, mesmo que já tenha passado
}

// Maintenance é uma manutenção programada (migração 0135): a queda dentro dela é prevista.
type Maintenance struct {
	From, Until time.Time
	Note        string // o que dizer a quem usa
}

// During diz se a manutenção acontece em at; Ahead, se ainda vai acontecer.
func (m *Maintenance) During(at time.Time) bool {
	return m != nil && !at.Before(m.From) && at.Before(m.Until)
}

func (m *Maintenance) Ahead(at time.Time) bool { return m != nil && at.Before(m.From) }

// maintEarly: quem vai mexer costuma derrubar o sistema um pouco antes da hora.
const maintEarly = 10 * time.Minute

// covers diz se a queda que começou em at é a da manutenção.
func (m *Maintenance) covers(at time.Time) bool {
	return m != nil && !at.Before(m.From.Add(-maintEarly)) && at.Before(m.Until)
}

// Maintaining diz se o que se passa com o sistema em at é a manutenção: está na hora dela ou, se ele já caiu, quase.
func (s System) Maintaining(at time.Time) bool {
	return s.Maint.During(at) || s.State.Status == uptime.Down && s.Maint.covers(at)
}

// Overran diz se o sistema caiu na manutenção, a hora dela passou e ele não voltou.
func (s System) Overran(at time.Time) bool {
	return s.State.Status == uptime.Down && s.Maint.covers(s.State.Since) && !at.Before(s.Maint.Until)
}

// SystemCheck é o resultado de uma conferência, para gravar. Address: o endereço conferido; se o cadastro
// mudou nesse meio-tempo, o resultado é do endereço antigo e não vale.
type SystemCheck struct {
	ID      int64
	Address string
	State   uptime.State
	Change  uptime.Change
}

// SystemOutage é uma queda. End nil: ainda fora.
type SystemOutage struct {
	ID, SystemID int64
	Name         string
	Shown        bool
	Start        time.Time
	End          *time.Time
	Reason       string
	Planned      bool // dentro de uma manutenção programada
}

// overrun começa o motivo da queda que sobrou de uma manutenção.
const overrun = "a manutenção programada acabou, e ele não voltou: "

// MaxSystems: quantos cabem no cadastro.
const MaxSystems = 60

var (
	ErrSystemsFull = errors.New("o cadastro de sistemas está cheio")
	ErrSystemName  = errors.New("já há um sistema com esse nome")
	ErrNoSystem    = errors.New("o sistema não está mais no cadastro")
)

// Systems: todos, por nome.
func (p *Postgres) Systems(ctx context.Context) ([]System, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, name, address, hint, shown, balloon, created_at, updated_at, updated_by, status, since, checked_at, took_ms, slow, reason, note, cert_until,
			maint_from, maint_until, maint_note
		FROM systems ORDER BY lower(name), id LIMIT $1`, MaxSystems)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s System, err error) {
		var since, checked, cert, from, until *time.Time
		var took int64
		var note string
		err = r.Scan(&s.ID, &s.Name, &s.Address, &s.Hint, &s.Shown, &s.Balloon, &s.CreatedAt, &s.UpdatedAt, &s.UpdatedBy,
			&s.State.Status, &since, &checked, &took, &s.State.Slow, &s.State.Reason, &s.State.Note, &cert, &from, &until, &note)
		if from != nil && until != nil {
			s.Maint = &Maintenance{From: from.UTC(), Until: until.UTC(), Note: note}
		}
		s.CreatedAt, s.UpdatedAt = s.CreatedAt.UTC(), s.UpdatedAt.UTC()
		s.State.Took = time.Duration(took) * time.Millisecond
		for _, x := range []struct {
			from *time.Time
			to   *time.Time
		}{{since, &s.State.Since}, {checked, &s.State.CheckedAt}, {cert, &s.State.CertUntil}} {
			if x.from != nil {
				*x.to = x.from.UTC()
			}
		}
		return s, err
	})
}

// SaveSystem inclui (ID 0) ou altera. Trocar o endereço recomeça a conferência do zero: a situação e a
// queda em aberto eram do outro.
func (p *Postgres) SaveSystem(ctx context.Context, s System) (id int64, err error) {
	texto.CleanAll(&s)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if s.ID == 0 {
		err = tx.QueryRow(ctx, `
			INSERT INTO systems (name, address, hint, shown, balloon, created_at, updated_at, updated_by) VALUES ($1, $2, $3, $4, $5, $6, $6, $7) RETURNING id`,
			s.Name, s.Address, s.Hint, s.Shown, s.Balloon, s.UpdatedAt, s.UpdatedBy).Scan(&id)
	} else {
		if _, err = tx.Exec(ctx, `
			UPDATE system_outages o SET ended_at = $3 FROM systems s
			WHERE s.id = $1 AND s.address <> $2 AND o.system_id = s.id AND o.ended_at IS NULL`, s.ID, s.Address, s.UpdatedAt); err != nil {
			return 0, err
		}
		err = tx.QueryRow(ctx, `
			UPDATE systems SET name = $2, address = $3, hint = $4, shown = $5, balloon = $6, updated_at = $7, updated_by = $8,
				status = CASE WHEN address = $3 THEN status ELSE '' END,
				since = CASE WHEN address = $3 THEN since END,
				checked_at = CASE WHEN address = $3 THEN checked_at END,
				took_ms = CASE WHEN address = $3 THEN took_ms ELSE 0 END,
				slow = address = $3 AND slow,
				reason = CASE WHEN address = $3 THEN reason ELSE '' END,
				note = CASE WHEN address = $3 THEN note ELSE '' END,
				cert_until = CASE WHEN address = $3 THEN cert_until END
			WHERE id = $1 RETURNING id`, s.ID, s.Name, s.Address, s.Hint, s.Shown, s.Balloon, s.UpdatedAt, s.UpdatedBy).Scan(&id)
	}
	var pe *pgconn.PgError
	switch {
	case errors.As(err, &pe) && pe.Code == pgUniqueViolation:
		return 0, ErrSystemName
	case errors.Is(err, pgx.ErrNoRows):
		return 0, ErrNoSystem
	case err != nil:
		return 0, err
	}
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM systems`).Scan(&n); err != nil {
		return 0, err
	}
	if n > MaxSystems {
		return 0, ErrSystemsFull
	}
	return id, tx.Commit(ctx)
}

// SetSystemMaintenance marca a manutenção programada; nil cancela. Se agora já não é hora dela, a queda em aberto
// deixa de ser prevista.
func (p *Postgres) SetSystemMaintenance(ctx context.Context, id int64, m *Maintenance, by string, at time.Time) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var from, until *time.Time
	note := ""
	if m != nil {
		from, until, note = &m.From, &m.Until, texto.Clean(m.Note)
	}
	t, err := tx.Exec(ctx, `UPDATE systems SET maint_from = $2, maint_until = $3, maint_note = $4, updated_at = $5, updated_by = $6 WHERE id = $1`, id, from, until, note, at, texto.Clean(by))
	if err != nil {
		return err
	}
	if t.RowsAffected() == 0 {
		return ErrNoSystem
	}
	if !m.covers(at) {
		if _, err := tx.Exec(ctx, `UPDATE system_outages SET planned = false WHERE system_id = $1 AND ended_at IS NULL`, id); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// DeleteSystem tira do cadastro, com o histórico dele.
func (p *Postgres) DeleteSystem(ctx context.Context, id int64) (bool, error) {
	t, err := p.pool.Exec(ctx, `DELETE FROM systems WHERE id = $1`, id)
	return t.RowsAffected() > 0, err
}

// SaveSystemChecks grava uma passada, com as quedas que começaram e as que terminaram.
func (p *Postgres) SaveSystemChecks(ctx context.Context, list []SystemCheck) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	for _, c := range list {
		texto.CleanAll(&c)
		t, err := tx.Exec(ctx, `
			UPDATE systems SET status = $3, since = $4, checked_at = $5, took_ms = $6, slow = $7, reason = $8, note = $9, cert_until = $10
			WHERE id = $1 AND address = $2`,
			c.ID, c.Address, c.State.Status, nullTime(c.State.Since), nullTime(c.State.CheckedAt), min(c.State.Took.Milliseconds(), 1<<30), c.State.Slow, c.State.Reason, c.State.Note, nullTime(c.State.CertUntil))
		if err != nil {
			return err
		}
		if t.RowsAffected() == 0 { // apagado, ou com outro endereço
			continue
		}
		switch c.Change {
		case uptime.Fell:
			_, err = tx.Exec(ctx, `
				INSERT INTO system_outages (system_id, started_at, reason, planned)
				SELECT id, $2, $3, coalesce($2 >= maint_from - $4::interval AND $2 < maint_until, false) FROM systems WHERE id = $1 ON CONFLICT DO NOTHING`, c.ID, c.State.Since, c.State.Reason, maintEarly)
		case uptime.Back:
			_, err = tx.Exec(ctx, `UPDATE system_outages SET ended_at = greatest($2, started_at) WHERE system_id = $1 AND ended_at IS NULL`, c.ID, c.State.Since)
		}
		if err != nil {
			return err
		}
		if c.State.Status == uptime.Down { // a janela acabou, e ele não voltou: daqui em diante é uma queda
			var until time.Time
			var reason string
			err := tx.QueryRow(ctx, `
				UPDATE system_outages o SET ended_at = s.maint_until FROM systems s
				WHERE s.id = $1 AND o.system_id = s.id AND o.ended_at IS NULL AND o.planned AND s.maint_until <= $2 RETURNING s.maint_until, o.reason`, c.ID, c.State.CheckedAt).Scan(&until, &reason)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err == nil {
				_, err = tx.Exec(ctx, `INSERT INTO system_outages (system_id, started_at, reason) VALUES ($1, $2, $3)`, c.ID, until, overrun+reason)
			}
			if err != nil {
				return err
			}
		}
	}
	return tx.Commit(ctx)
}

// SystemOutages: as quedas em aberto e as que terminaram depois de since, da mais nova para a mais antiga.
func (p *Postgres) SystemOutages(ctx context.Context, since time.Time, limit int) ([]SystemOutage, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT o.id, o.system_id, s.name, s.shown, o.started_at, o.ended_at, o.reason, o.planned FROM system_outages o JOIN systems s ON s.id = o.system_id
		WHERE o.ended_at IS NULL OR o.ended_at > $1 ORDER BY o.started_at DESC, o.id DESC LIMIT $2`, since, limitOr(limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o SystemOutage, err error) {
		err = r.Scan(&o.ID, &o.SystemID, &o.Name, &o.Shown, &o.Start, &o.End, &o.Reason, &o.Planned)
		o.Start, o.End = o.Start.UTC(), utc(o.End)
		return o, err
	})
}

type memSystems struct {
	list    []System
	outages []SystemOutage // ID = posição + 1
	seq     int64
}

func (m *Memory) Systems(context.Context) ([]System, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := slices.Clone(m.systems.list)
	slices.SortStableFunc(out, func(a, b System) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (m *Memory) SaveSystem(_ context.Context, s System) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&s)
	if slices.ContainsFunc(m.systems.list, func(o System) bool { return o.ID != s.ID && strings.EqualFold(o.Name, s.Name) }) {
		return 0, ErrSystemName
	}
	s.UpdatedAt = s.UpdatedAt.UTC()
	if s.ID == 0 {
		if len(m.systems.list) >= MaxSystems {
			return 0, ErrSystemsFull
		}
		m.systems.seq++
		s.ID, s.CreatedAt, s.State, s.Maint = m.systems.seq, s.UpdatedAt, uptime.State{}, nil
		m.systems.list = append(m.systems.list, s)
		return s.ID, nil
	}
	i := slices.IndexFunc(m.systems.list, func(o System) bool { return o.ID == s.ID })
	if i < 0 {
		return 0, ErrNoSystem
	}
	old := m.systems.list[i]
	s.CreatedAt, s.State, s.Maint = old.CreatedAt, old.State, old.Maint
	if old.Address != s.Address {
		s.State = uptime.State{}
		m.closeOutage(s.ID, s.UpdatedAt)
	}
	m.systems.list[i] = s
	return s.ID, nil
}

func (m *Memory) closeOutage(system int64, at time.Time) {
	for i := range m.systems.outages {
		if o := &m.systems.outages[i]; o.SystemID == system && o.End == nil {
			if at.Before(o.Start) {
				at = o.Start
			}
			at = at.UTC()
			o.End = &at
		}
	}
}

func (m *Memory) SetSystemMaintenance(_ context.Context, id int64, x *Maintenance, by string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.systems.list, func(o System) bool { return o.ID == id })
	if i < 0 {
		return ErrNoSystem
	}
	s := &m.systems.list[i]
	s.UpdatedAt, s.UpdatedBy, s.Maint = at.UTC(), texto.Clean(by), nil
	if x != nil {
		s.Maint = &Maintenance{From: x.From.UTC(), Until: x.Until.UTC(), Note: texto.Clean(x.Note)}
	}
	if x.covers(at) {
		return nil
	}
	for j := range m.systems.outages {
		if o := &m.systems.outages[j]; o.SystemID == id && o.End == nil {
			o.Planned = false
		}
	}
	return nil
}

func (m *Memory) DeleteSystem(_ context.Context, id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.systems.list)
	m.systems.list = slices.DeleteFunc(m.systems.list, func(s System) bool { return s.ID == id })
	return len(m.systems.list) < n, nil
}

func (m *Memory) SaveSystemChecks(_ context.Context, list []SystemCheck) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range list {
		texto.CleanAll(&c)
		i := slices.IndexFunc(m.systems.list, func(s System) bool { return s.ID == c.ID && s.Address == c.Address })
		if i < 0 {
			continue
		}
		s := &m.systems.list[i]
		s.State = uptime.State{Status: c.State.Status, Since: c.State.Since.UTC(), CheckedAt: c.State.CheckedAt.UTC(), Took: c.State.Took.Truncate(time.Millisecond),
			Slow: c.State.Slow, Reason: c.State.Reason, Note: c.State.Note, CertUntil: c.State.CertUntil.UTC()}
		switch c.Change {
		case uptime.Fell:
			if !slices.ContainsFunc(m.systems.outages, func(o SystemOutage) bool { return o.SystemID == c.ID && o.End == nil }) {
				m.systems.outages = append(m.systems.outages, SystemOutage{ID: int64(len(m.systems.outages) + 1), SystemID: c.ID, Start: c.State.Since.UTC(), Reason: c.State.Reason, Planned: s.Maint.covers(c.State.Since)})
			}
		case uptime.Back:
			m.closeOutage(c.ID, c.State.Since)
		}
		if j := slices.IndexFunc(m.systems.outages, func(o SystemOutage) bool { return o.SystemID == c.ID && o.End == nil && o.Planned }); j >= 0 &&
			c.State.Status == uptime.Down && s.Maint != nil && !c.State.CheckedAt.Before(s.Maint.Until) {
			until, reason := s.Maint.Until, m.systems.outages[j].Reason
			m.systems.outages[j].End = &until
			m.systems.outages = append(m.systems.outages, SystemOutage{ID: int64(len(m.systems.outages) + 1), SystemID: c.ID, Start: until, Reason: overrun + reason})
		}
	}
	return nil
}

func (m *Memory) SystemOutages(_ context.Context, since time.Time, limit int) ([]SystemOutage, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []SystemOutage
	for _, o := range m.systems.outages {
		i := slices.IndexFunc(m.systems.list, func(s System) bool { return s.ID == o.SystemID })
		if i < 0 || o.End != nil && !o.End.After(since) {
			continue
		}
		o.Name, o.Shown = m.systems.list[i].Name, m.systems.list[i].Shown
		out = append(out, o)
	}
	slices.SortStableFunc(out, func(a, b SystemOutage) int { return cmp.Or(b.Start.Compare(a.Start), cmp.Compare(b.ID, a.ID)) })
	return out[:min(len(out), limitOr(limit, 200))], nil
}
