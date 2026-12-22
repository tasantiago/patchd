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

	"github.com/tasantiago/patchd/internal/helpdesk"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Pedidos de ajuda (migração 0107, docs/pedir-ajuda.md). As regras são de internal/helpdesk.

// HelpFilter: os preenchidos valem juntos.
type HelpFilter struct {
	Open      bool
	Closed    bool
	Account   string // sem diferenciar maiúsculas
	MachineID string
	Since     time.Time // abertos depois disto
	Limit     int       // 0: 200
}

const helpCols = `id, coalesce(machine_id, ''), account, person, category, body, contact, state, level, assigned, created_at, updated_at, assigned_at, closed_at, closed_by, version, opened_by, return_at, rating`

func scanHelp(r pgx.CollectableRow) (t helpdesk.Ticket, err error) {
	err = r.Scan(&t.ID, &t.MachineID, &t.Account, &t.Person, &t.Category, &t.Text, &t.Contact, &t.State, &t.Level, &t.Assigned, &t.CreatedAt, &t.UpdatedAt,
		&t.AssignedAt, &t.ClosedAt, &t.ClosedBy, &t.Version, &t.OpenedBy, &t.ReturnAt, &t.Rating)
	t.CreatedAt, t.UpdatedAt, t.AssignedAt, t.ClosedAt = t.CreatedAt.UTC(), t.UpdatedAt.UTC(), utc(t.AssignedAt), utc(t.ClosedAt)
	return t, err
}

// openedEvent: a primeira linha do histórico.
func openedEvent(t helpdesk.Ticket) helpdesk.Event {
	if t.OpenedBy != "" {
		return helpdesk.Event{At: t.CreatedAt, By: t.OpenedBy, Kind: helpdesk.Phoned, Public: true}
	}
	return helpdesk.Event{At: t.CreatedAt, By: t.Account, Kind: helpdesk.Opened, Public: true}
}

func insertHelpEvent(ctx context.Context, tx pgx.Tx, ticket int64, e helpdesk.Event) error {
	_, err := tx.Exec(ctx, `INSERT INTO help_events (ticket_id, at, by_name, kind, body, public) VALUES ($1, $2, $3, $4, $5, $6)`,
		ticket, e.At, texto.Clean(e.By), e.Kind, texto.Clean(e.Text), e.Public)
	return err
}

// CreateHelpTicket grava o pedido novo e a primeira linha do histórico.
func (p *Postgres) CreateHelpTicket(ctx context.Context, t helpdesk.Ticket) (id int64, err error) {
	texto.CleanAll(&t)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `
		INSERT INTO help_tickets (machine_id, account, person, category, body, contact, state, level, created_at, updated_at, opened_by)
		VALUES (nullif($1, ''), $2, $3, $4, $5, $6, 'novo', 1, $7, $7, $8) RETURNING id`,
		t.MachineID, t.Account, t.Person, t.Category, t.Text, t.Contact, t.CreatedAt, t.OpenedBy).Scan(&id); err != nil {
		return 0, err
	}
	if err := insertHelpEvent(ctx, tx, id, openedEvent(t)); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

// HelpTicket: um pedido, com o histórico do mais antigo para o mais novo.
func (p *Postgres) HelpTicket(ctx context.Context, id int64) (t helpdesk.Ticket, evs []helpdesk.Event, ok bool, err error) {
	rows, err := p.pool.Query(ctx, `SELECT `+helpCols+` FROM help_tickets WHERE id = $1`, id)
	if err != nil {
		return t, nil, false, err
	}
	if t, err = pgx.CollectExactlyOneRow(rows, scanHelp); errors.Is(err, pgx.ErrNoRows) {
		return t, nil, false, nil
	} else if err != nil {
		return t, nil, false, err
	}
	evs, err = p.HelpEvents(ctx, []int64{id})
	return t, evs, err == nil, err
}

// HelpEvents: o histórico dos pedidos, na ordem.
func (p *Postgres) HelpEvents(ctx context.Context, ids []int64) ([]helpdesk.Event, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, ticket_id, at, by_name, kind, body, public FROM help_events WHERE ticket_id = ANY($1) ORDER BY id`, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanHelpEvent)
}

// HelpEventsOf: as linhas desses tipos desde since, em ordem, dos pedidos que existem.
func (p *Postgres) HelpEventsOf(ctx context.Context, kinds []string, since time.Time, limit int) ([]helpdesk.Event, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, ticket_id, at, by_name, kind, body, public FROM help_events WHERE kind = ANY($1) AND at >= $2 ORDER BY id LIMIT $3`, kinds, since, limitOr(limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanHelpEvent)
}

func scanHelpEvent(r pgx.CollectableRow) (e helpdesk.Event, err error) {
	err = r.Scan(&e.ID, &e.TicketID, &e.At, &e.By, &e.Kind, &e.Text, &e.Public)
	e.At = e.At.UTC()
	return e, err
}

// HelpTickets: os pedidos do filtro, do mais novo para o mais antigo.
func (p *Postgres) HelpTickets(ctx context.Context, f HelpFilter) ([]helpdesk.Ticket, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT `+helpCols+` FROM help_tickets
		WHERE (NOT $1 OR state IN ('novo', 'atendendo')) AND (NOT $2 OR state IN ('resolvido', 'cancelado')) AND ($3 = '' OR lower(account) = lower($3))
		  AND ($4 = '' OR machine_id = $4) AND ($5::timestamptz IS NULL OR created_at >= $5)
		ORDER BY id DESC LIMIT $6`, f.Open, f.Closed, f.Account, f.MachineID, nullTime(f.Since), limitOr(f.Limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanHelp)
}

// SaveHelpTicket grava a mudança (de helpdesk.Apply) e a linha do histórico, juntas. Se alguém
// mudou o pedido depois da leitura: helpdesk.ErrConflict.
func (p *Postgres) SaveHelpTicket(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event) error {
	return p.saveHelp(ctx, t, e, nil)
}

// SaveHelpPhoto grava a foto da tela, a mudança do pedido e a linha do histórico, juntas.
func (p *Postgres) SaveHelpPhoto(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event, s helpdesk.Screenshot) error {
	return p.saveHelp(ctx, t, e, &s)
}

// HelpPhotos: as fotos do pedido, em ordem, sem a imagem.
func (p *Postgres) HelpPhotos(ctx context.Context, ticket int64) ([]helpdesk.Screenshot, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, at, width, height FROM help_photos WHERE ticket_id = $1 ORDER BY id`, ticket)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s helpdesk.Screenshot, err error) {
		err = r.Scan(&s.ID, &s.At, &s.W, &s.H)
		s.At = s.At.UTC()
		return s, err
	})
}

// HelpPhoto: uma foto deste pedido, com a imagem.
func (p *Postgres) HelpPhoto(ctx context.Context, ticket, id int64) (s helpdesk.Screenshot, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `SELECT id, at, width, height, jpeg FROM help_photos WHERE ticket_id = $1 AND id = $2`, ticket, id).Scan(&s.ID, &s.At, &s.W, &s.H, &s.JPEG)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false, nil
	}
	s.At = s.At.UTC()
	return s, err == nil, err
}

func (p *Postgres) saveHelp(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event, s *helpdesk.Screenshot) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE help_tickets SET state = $3, level = $4, assigned = $5, updated_at = $6, assigned_at = $7, closed_at = $8, closed_by = $9, return_at = $10, rating = $11, version = version + 1
		WHERE id = $1 AND version = $2`, t.ID, t.Version, t.State, t.Level, texto.Clean(t.Assigned), t.UpdatedAt, t.AssignedAt, t.ClosedAt, texto.Clean(t.ClosedBy), t.ReturnAt, t.Rating)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return helpdesk.ErrConflict
	}
	if err := insertHelpEvent(ctx, tx, t.ID, e); err != nil {
		return err
	}
	if s != nil {
		if _, err := tx.Exec(ctx, `INSERT INTO help_photos (ticket_id, at, width, height, jpeg) VALUES ($1, $2, $3, $4, $5)`, t.ID, e.At, s.W, s.H, s.JPEG); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// memHelp: o mesmo, na memória.
type memHelp struct {
	tickets   []helpdesk.Ticket // o ID é a posição + 1
	events    []helpdesk.Event
	photos    []memPhoto // o ID é a posição + 1
	canned    []helpdesk.Canned
	cannedSeq int64
}

func (m *Memory) CreateHelpTicket(_ context.Context, t helpdesk.Ticket) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&t)
	t.ID, t.State, t.Level, t.Version = int64(len(m.help.tickets)+1), protocol.HelpNew, 1, 1
	t.CreatedAt = t.CreatedAt.UTC()
	t.UpdatedAt = t.CreatedAt
	m.help.tickets = append(m.help.tickets, t)
	e := openedEvent(t)
	e.TicketID = t.ID
	m.addHelpEvent(e)
	return t.ID, nil
}

func (m *Memory) addHelpEvent(e helpdesk.Event) {
	e.ID, e.At, e.By, e.Text = int64(len(m.help.events)+1), e.At.UTC(), texto.Clean(e.By), texto.Clean(e.Text)
	m.help.events = append(m.help.events, e)
}

func (m *Memory) HelpTicket(ctx context.Context, id int64) (helpdesk.Ticket, []helpdesk.Event, bool, error) {
	evs, _ := m.HelpEvents(ctx, []int64{id})
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.help.tickets)) {
		return helpdesk.Ticket{}, nil, false, nil
	}
	return m.help.tickets[id-1], evs, true, nil
}

func (m *Memory) HelpEvents(_ context.Context, ids []int64) ([]helpdesk.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []helpdesk.Event{}
	for _, e := range m.help.events {
		if slices.Contains(ids, e.TicketID) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) HelpEventsOf(_ context.Context, kinds []string, since time.Time, limit int) ([]helpdesk.Event, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []helpdesk.Event{}
	for _, e := range m.help.events {
		if len(out) < limitOr(limit, 200) && slices.Contains(kinds, e.Kind) && !e.At.Before(since) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) HelpTickets(_ context.Context, f HelpFilter) ([]helpdesk.Ticket, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []helpdesk.Ticket{}
	for _, t := range slices.Backward(m.help.tickets) {
		open := protocol.HelpOpen(t.State)
		if len(out) == limitOr(f.Limit, 200) || f.Open && !open || f.Closed && open || f.Account != "" && !strings.EqualFold(f.Account, t.Account) ||
			f.MachineID != "" && f.MachineID != t.MachineID || t.CreatedAt.Before(f.Since) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

func (m *Memory) SaveHelpTicket(_ context.Context, t helpdesk.Ticket, e helpdesk.Event) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t.ID < 1 || t.ID > int64(len(m.help.tickets)) || m.help.tickets[t.ID-1].Version != t.Version {
		return helpdesk.ErrConflict
	}
	o := &m.help.tickets[t.ID-1]
	o.State, o.Level, o.Assigned, o.UpdatedAt, o.AssignedAt, o.ClosedAt, o.ClosedBy = t.State, t.Level, t.Assigned, t.UpdatedAt.UTC(), utc(t.AssignedAt), utc(t.ClosedAt), t.ClosedBy
	o.ReturnAt, o.Rating = utc(t.ReturnAt), t.Rating
	o.Version++
	e.TicketID = t.ID
	m.addHelpEvent(e)
	return nil
}

type memPhoto struct {
	ticket int64
	helpdesk.Screenshot
}

func (m *Memory) SaveHelpPhoto(ctx context.Context, t helpdesk.Ticket, e helpdesk.Event, s helpdesk.Screenshot) error {
	if err := m.SaveHelpTicket(ctx, t, e); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s.ID, s.At, s.JPEG = int64(len(m.help.photos)+1), e.At.UTC(), slices.Clone(s.JPEG)
	m.help.photos = append(m.help.photos, memPhoto{t.ID, s})
	return nil
}

func (m *Memory) HelpPhotos(_ context.Context, ticket int64) ([]helpdesk.Screenshot, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []helpdesk.Screenshot{}
	for _, p := range m.help.photos {
		if p.ticket == ticket {
			p.JPEG = nil
			out = append(out, p.Screenshot)
		}
	}
	return out, nil
}

func (m *Memory) HelpPhoto(_ context.Context, ticket, id int64) (helpdesk.Screenshot, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.help.photos)) || m.help.photos[id-1].ticket != ticket {
		return helpdesk.Screenshot{}, false, nil
	}
	return m.help.photos[id-1].Screenshot, true, nil
}

// --- Respostas prontas (migração 0113) -----------------------------------------------------

// ErrCannedExists: já há uma resposta pronta com esse título.
var ErrCannedExists = errors.New("já há uma resposta com esse título")

// HelpCanned: as respostas prontas, pelo título.
func (p *Postgres) HelpCanned(ctx context.Context) ([]helpdesk.Canned, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, title, body FROM help_canned ORDER BY lower(title), id LIMIT 200`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c helpdesk.Canned, err error) {
		err = r.Scan(&c.ID, &c.Title, &c.Text)
		return c, err
	})
}

// AddHelpCanned grava a resposta pronta. Título repetido: ErrCannedExists.
func (p *Postgres) AddHelpCanned(ctx context.Context, c helpdesk.Canned, by string, at time.Time) (id int64, err error) {
	texto.CleanAll(&c)
	err = p.pool.QueryRow(ctx, `INSERT INTO help_canned (title, body, created_at, created_by) VALUES ($1, $2, $3, $4) RETURNING id`, c.Title, c.Text, at, texto.Clean(by)).Scan(&id)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == pgUniqueViolation {
		return 0, ErrCannedExists
	}
	return id, err
}

// DeleteHelpCanned tira a resposta pronta.
func (p *Postgres) DeleteHelpCanned(ctx context.Context, id int64) (bool, error) {
	t, err := p.pool.Exec(ctx, `DELETE FROM help_canned WHERE id = $1`, id)
	return t.RowsAffected() > 0, err
}

func (m *Memory) HelpCanned(context.Context) ([]helpdesk.Canned, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]helpdesk.Canned{}, m.help.canned...)
	slices.SortFunc(out, func(a, b helpdesk.Canned) int {
		return cmp.Or(strings.Compare(strings.ToLower(a.Title), strings.ToLower(b.Title)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (m *Memory) AddHelpCanned(_ context.Context, c helpdesk.Canned, _ string, _ time.Time) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&c)
	if slices.ContainsFunc(m.help.canned, func(o helpdesk.Canned) bool { return strings.EqualFold(o.Title, c.Title) }) {
		return 0, ErrCannedExists
	}
	m.help.cannedSeq++
	c.ID = m.help.cannedSeq
	m.help.canned = append(m.help.canned, c)
	return c.ID, nil
}

func (m *Memory) DeleteHelpCanned(_ context.Context, id int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := len(m.help.canned)
	m.help.canned = slices.DeleteFunc(m.help.canned, func(c helpdesk.Canned) bool { return c.ID == id })
	return len(m.help.canned) < n, nil
}
