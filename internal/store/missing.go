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

// ErrMissing: a máquina tem um caso de desaparecimento aberto e não pode ser aposentada: a
// credencial deixaria de valer, e ela nunca mais daria sinal.
var ErrMissing = errors.New("a máquina está marcada como desaparecida: encerre o caso antes de aposentar")

// Por que o computador está desaparecido.
const (
	MissingStolen  = "roubado"
	MissingLost    = "perdido"
	MissingUnfound = "nao-localizado"
)

const (
	// MaxMissingNote: o texto de abrir e de encerrar o caso, em caracteres.
	MaxMissingNote = 1000
	// maxSightings: os lugares guardados por caso.
	maxSightings = 300
)

// MissingCase é um computador roubado, perdido ou não localizado (migração 0116,
// docs/desaparecidos.md). Um aberto por máquina.
type MissingCase struct {
	ID        int64
	MachineID string
	Kind      string
	Note      string
	OpenedAt  time.Time
	OpenedBy  string
	ClosedAt  *time.Time
	ClosedBy  string
	CloseNote string
	Sightings int       // os lugares de onde ela falou desde que o caso abriu
	LastSeen  time.Time // a última vez; zero: nunca
}

// MissingSighting é um lugar de onde o computador falou com o caso aberto.
type MissingSighting struct {
	ID          int64
	CaseID      int64
	MachineID   string // a do caso (só na leitura)
	Kind        string // o do caso (só na leitura)
	First, Last time.Time
	Contacts    int
	Relay       bool   // fora da rede, pelo relé: o servidor não vê o endereço de origem
	Addr        string // o que o servidor viu (vazio pelo relé)
	Net         string // os endereços que a máquina informou
	People      string // quem estava com a sessão ativa
}

// MissingFilter: MachineID vazio, todas; Open, só os abertos.
type MissingFilter struct {
	ID        int64
	MachineID string
	Open      bool
	Limit     int
}

// SightingFilter: CaseID zero, de todos os casos; Open, só dos abertos; Since, os lugares novos desde então.
type SightingFilter struct {
	CaseID int64
	Open   bool
	Since  time.Time
	Limit  int
}

// OpenMissingCase abre o caso. ok falso: a máquina não está no parque ou já tem um caso aberto.
func (p *Postgres) OpenMissingCase(ctx context.Context, c MissingCase) (id int64, ok bool, err error) {
	texto.CleanAll(&c)
	err = p.pool.QueryRow(ctx, `
		INSERT INTO missing_cases (machine_id, kind, note, opened_at, opened_by) SELECT id, $2, $3, $4, $5 FROM machines WHERE id = $1 AND retired_at IS NULL
		ON CONFLICT (machine_id) WHERE closed_at IS NULL DO NOTHING RETURNING id`, c.MachineID, c.Kind, c.Note, c.OpenedAt, c.OpenedBy).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	return id, err == nil, err
}

// CloseMissingCase encerra o caso. ok: ele estava aberto.
func (p *Postgres) CloseMissingCase(ctx context.Context, id int64, by, note string, at time.Time) (bool, error) {
	t, err := p.pool.Exec(ctx, `UPDATE missing_cases SET closed_at = $2, closed_by = $3, close_note = $4 WHERE id = $1 AND closed_at IS NULL`,
		id, at, texto.Clean(by), texto.Clean(note))
	return t.RowsAffected() > 0, err
}

// MissingCases: os abertos antes, do mais novo para o mais antigo.
func (p *Postgres) MissingCases(ctx context.Context, f MissingFilter) ([]MissingCase, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT c.id, c.machine_id, c.kind, c.note, c.opened_at, c.opened_by, c.closed_at, c.closed_by, c.close_note, count(s.id), max(s.last_at)
		FROM missing_cases c LEFT JOIN missing_sightings s ON s.case_id = c.id
		WHERE ($1::bigint = 0 OR c.id = $1) AND ($2 = '' OR c.machine_id = $2) AND (NOT $3 OR c.closed_at IS NULL)
		GROUP BY c.id ORDER BY (c.closed_at IS NULL) DESC, c.id DESC LIMIT $4`, f.ID, f.MachineID, f.Open, limitOr(f.Limit, 500))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (c MissingCase, err error) {
		var last *time.Time
		err = r.Scan(&c.ID, &c.MachineID, &c.Kind, &c.Note, &c.OpenedAt, &c.OpenedBy, &c.ClosedAt, &c.ClosedBy, &c.CloseNote, &c.Sightings, &last)
		c.OpenedAt, c.ClosedAt = c.OpenedAt.UTC(), utc(c.ClosedAt)
		if last != nil {
			c.LastSeen = last.UTC()
		}
		return c, err
	})
}

// AddMissingSighting guarda de onde a máquina falou, no caso aberto dela (sem caso, nada). O mesmo
// lugar só conta mais um contato.
func (p *Postgres) AddMissingSighting(ctx context.Context, machineID string, s MissingSighting) error {
	texto.CleanAll(&s)
	_, err := p.pool.Exec(ctx, `
		INSERT INTO missing_sightings (case_id, first_at, last_at, relay, addr, net, people)
		SELECT c.id, $2, $2, $3, $4, $5, $6 FROM missing_cases c
		WHERE c.machine_id = $1 AND c.closed_at IS NULL
		  AND ((SELECT count(*) FROM missing_sightings x WHERE x.case_id = c.id) < $7
		    OR EXISTS (SELECT 1 FROM missing_sightings x WHERE x.case_id = c.id AND x.relay = $3 AND x.addr = $4 AND x.net = $5 AND x.people = $6))
		ON CONFLICT (case_id, relay, addr, net, people) DO UPDATE SET last_at = greatest(missing_sightings.last_at, $2), contacts = missing_sightings.contacts + 1`,
		machineID, s.Last, s.Relay, s.Addr, s.Net, s.People, maxSightings)
	return err
}

// MissingSightings: os lugares, do último contato para o mais antigo.
func (p *Postgres) MissingSightings(ctx context.Context, f SightingFilter) ([]MissingSighting, error) {
	var since *time.Time
	if !f.Since.IsZero() {
		since = &f.Since
	}
	rows, err := p.pool.Query(ctx, `
		SELECT s.id, s.case_id, c.machine_id, c.kind, s.first_at, s.last_at, s.contacts, s.relay, s.addr, s.net, s.people
		FROM missing_sightings s JOIN missing_cases c ON c.id = s.case_id
		WHERE ($1::bigint = 0 OR s.case_id = $1) AND (NOT $2 OR c.closed_at IS NULL) AND ($3::timestamptz IS NULL OR s.first_at >= $3)
		ORDER BY s.last_at DESC, s.id DESC LIMIT $4`, f.CaseID, f.Open, since, limitOr(f.Limit, maxSightings))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (s MissingSighting, err error) {
		err = r.Scan(&s.ID, &s.CaseID, &s.MachineID, &s.Kind, &s.First, &s.Last, &s.Contacts, &s.Relay, &s.Addr, &s.Net, &s.People)
		s.First, s.Last = s.First.UTC(), s.Last.UTC()
		return s, err
	})
}

// mergeMissing: na mescla, os casos seguem com o equipamento. Se os dois registros têm um aberto,
// fica o do destino, e o outro encerra dizendo por quê.
func mergeMissing(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target, by string, at time.Time) error {
	if _, err := tx.Exec(ctx, `
		UPDATE missing_cases SET closed_at = $3, closed_by = $4, close_note = $5
		WHERE machine_id = $1 AND closed_at IS NULL AND EXISTS (SELECT 1 FROM missing_cases o WHERE o.machine_id = $2 AND o.closed_at IS NULL)`,
		source, target, at, by, mergedMissing); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE missing_cases SET machine_id = $2 WHERE machine_id = $1`, source, target)
	return err
}

const mergedMissing = "Registro incorporado a outro que já tinha um caso aberto"

// --- Memória --------------------------------------------------------------------------------

type memMissing struct {
	cases     []MissingCase // ID = posição + 1
	sightings []MissingSighting
}

// openMissing: a posição do caso aberto da máquina (-1: nenhum), com a trava já pega.
func (m *Memory) openMissing(machineID string) int {
	return slices.IndexFunc(m.missing.cases, func(c MissingCase) bool { return c.MachineID == machineID && c.ClosedAt == nil })
}

func (m *Memory) OpenMissingCase(_ context.Context, c MissingCase) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	mm := m.machines[c.MachineID]
	if mm == nil || !mm.retiredAt.IsZero() || m.openMissing(c.MachineID) >= 0 {
		return 0, false, nil
	}
	texto.CleanAll(&c)
	c.ID, c.OpenedAt, c.ClosedAt = int64(len(m.missing.cases)+1), c.OpenedAt.UTC(), nil
	m.missing.cases = append(m.missing.cases, c)
	return c.ID, true, nil
}

func (m *Memory) CloseMissingCase(_ context.Context, id int64, by, note string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if id < 1 || id > int64(len(m.missing.cases)) || m.missing.cases[id-1].ClosedAt != nil {
		return false, nil
	}
	c, at := &m.missing.cases[id-1], at.UTC()
	c.ClosedAt, c.ClosedBy, c.CloseNote = &at, texto.Clean(by), texto.Clean(note)
	return true, nil
}

func (m *Memory) MissingCases(_ context.Context, f MissingFilter) ([]MissingCase, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []MissingCase{}
	for _, open := range []bool{true, false} {
		for _, c := range slices.Backward(m.missing.cases) {
			if (c.ClosedAt == nil) != open || f.Open && !open || f.ID != 0 && c.ID != f.ID || f.MachineID != "" && c.MachineID != f.MachineID {
				continue
			}
			for _, s := range m.missing.sightings {
				if s.CaseID == c.ID {
					c.Sightings++
					if s.Last.After(c.LastSeen) {
						c.LastSeen = s.Last
					}
				}
			}
			out = append(out, c)
		}
	}
	return out[:min(len(out), limitOr(f.Limit, 500))], nil
}

func (m *Memory) AddMissingSighting(_ context.Context, machineID string, s MissingSighting) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := m.openMissing(machineID)
	if i < 0 {
		return nil
	}
	texto.CleanAll(&s)
	s.CaseID, s.Last = m.missing.cases[i].ID, s.Last.UTC()
	n := 0
	for k := range m.missing.sightings {
		x := &m.missing.sightings[k]
		if x.CaseID != s.CaseID {
			continue
		}
		if n++; x.Relay == s.Relay && x.Addr == s.Addr && x.Net == s.Net && x.People == s.People {
			x.Contacts++
			if s.Last.After(x.Last) {
				x.Last = s.Last
			}
			return nil
		}
	}
	if n >= maxSightings {
		return nil
	}
	s.ID, s.First, s.Contacts, s.MachineID, s.Kind = int64(len(m.missing.sightings)+1), s.Last, 1, "", ""
	m.missing.sightings = append(m.missing.sightings, s)
	return nil
}

func (m *Memory) MissingSightings(_ context.Context, f SightingFilter) ([]MissingSighting, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []MissingSighting{}
	for _, s := range m.missing.sightings {
		c := m.missing.cases[s.CaseID-1]
		if f.CaseID != 0 && s.CaseID != f.CaseID || f.Open && c.ClosedAt != nil || !f.Since.IsZero() && s.First.Before(f.Since) {
			continue
		}
		s.MachineID, s.Kind = c.MachineID, c.Kind
		out = append(out, s)
	}
	slices.SortFunc(out, func(x, y MissingSighting) int {
		if c := y.Last.Compare(x.Last); c != 0 {
			return c
		}
		return int(y.ID - x.ID)
	})
	return out[:min(len(out), limitOr(f.Limit, maxSightings))], nil
}

func (m *Memory) mergeMissing(source, target, by string, at time.Time) {
	if i := m.openMissing(source); i >= 0 && m.openMissing(target) >= 0 {
		c, at := &m.missing.cases[i], at.UTC()
		c.ClosedAt, c.ClosedBy, c.CloseNote = &at, by, mergedMissing
	}
	for i := range m.missing.cases {
		if m.missing.cases[i].MachineID == source {
			m.missing.cases[i].MachineID = target
		}
	}
}
