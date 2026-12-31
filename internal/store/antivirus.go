package store

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os computadores sem os serviços do antivírus cadastrado (migração 0180, docs/antivirus-servicos.md).

const (
	AntivirusAbsent  = "ausente" // nenhum sinal dele no computador
	AntivirusStopped = "parado"  // está instalado, e falta serviço rodando
)

// AntivirusAlert é um computador sem os serviços do antivírus.
type AntivirusAlert struct {
	ID           int64
	MachineID    string
	Kind, Detail string
	Since        time.Time // a primeira leitura sem os serviços
	SeenAt       time.Time // a leitura mais nova que confirma
	OpenedAt     time.Time
	ClosedAt     *time.Time
	Fixed        bool // fechou porque os serviços voltaram; senão, saiu da conferência
	AckBy        string
	AckNote      string
	AckAt        *time.Time
}

// AntivirusFinding é o que uma leitura mostrou. At: quando o servidor a recebeu.
type AntivirusFinding struct {
	MachineID, Kind, Detail string
	At                      time.Time
}

// AntivirusFilter: ClosedSince zero, qualquer um.
type AntivirusFilter struct {
	Open        bool
	ClosedSince time.Time
	Limit       int
}

// ServiceReading: os serviços em execução que o agente informou. Services nil: a coleta falhou, ou o agente não a faz.
type ServiceReading struct {
	MachineID string
	Services  *protocol.RunningServices
	At        *time.Time
}

const keepAntivirusAlerts = 90 * 24 * time.Hour

// ServiceReadings: a última de cada computador do parque.
func (p *Postgres) ServiceReadings(ctx context.Context) ([]ServiceReading, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, state->'services', state_at FROM machines WHERE retired_at IS NULL ORDER BY id COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (ServiceReading, error) {
		var s ServiceReading
		var raw []byte
		err := r.Scan(&s.MachineID, &raw, &s.At)
		if len(raw) > 0 && json.Unmarshal(raw, &s.Services) != nil {
			s.Services = nil
		}
		s.At = utc(s.At)
		return s, err
	})
}

// SaveAntivirusCheck grava uma passada. O alerta abre quando uma leitura confirma a primeira depois de confirm. fixed: os serviços estão rodando;
// out: o computador saiu da conferência. Quem não vem em nenhuma lista fica como estava: não deu para ler.
func (p *Postgres) SaveAntivirusCheck(ctx context.Context, found []AntivirusFinding, fixed, out []string, now time.Time, confirm time.Duration) (opened, closed int, err error) {
	n := len(found)
	ids, kinds, details, at := make([]string, n), make([]string, n), make([]string, n), make([]time.Time, n)
	for i, f := range found {
		ids[i], kinds[i], details[i], at[i] = f.MachineID, f.Kind, texto.Clean(f.Detail), f.At
	}
	fixed, out = append([]string{}, fixed...), append([]string{}, out...) // nil iria como NULL
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := tx.QueryRow(ctx, `
		WITH novos AS (
			INSERT INTO antivirus_alerts (machine_id, kind, detail, first_at, seen_at)
			SELECT f.id, f.kind, f.detail, f.at, f.at FROM unnest($1::text[], $2::text[], $3::text[], $4::timestamptz[]) AS f (id, kind, detail, at)
			JOIN machines m ON m.id = f.id AND m.retired_at IS NULL ORDER BY f.id
			ON CONFLICT (machine_id) WHERE closed_at IS NULL DO UPDATE SET kind = EXCLUDED.kind, detail = EXCLUDED.detail,
				seen_at = greatest(antivirus_alerts.seen_at, EXCLUDED.seen_at),
				opened_at = coalesce(antivirus_alerts.opened_at, CASE WHEN EXCLUDED.seen_at - antivirus_alerts.first_at >= $5::interval THEN $6::timestamptz END)
			RETURNING opened_at)
		SELECT count(*) FILTER (WHERE opened_at = $6) FROM novos`, ids, kinds, details, at, confirm, now).Scan(&opened); err != nil {
		return 0, 0, err
	}
	const over = `(machine_id = ANY($1) OR machine_id = ANY($2) OR EXISTS (SELECT 1 FROM machines m WHERE m.id = machine_id AND m.retired_at IS NOT NULL))`
	if _, err := tx.Exec(ctx, `DELETE FROM antivirus_alerts WHERE closed_at IS NULL AND opened_at IS NULL AND `+over, fixed, out); err != nil {
		return 0, 0, err
	}
	t, err := tx.Exec(ctx, `UPDATE antivirus_alerts SET closed_at = $3, fixed = machine_id = ANY($1) WHERE closed_at IS NULL AND `+over, fixed, out, now)
	if err != nil {
		return 0, 0, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM antivirus_alerts WHERE closed_at < $1`, now.Add(-keepAntivirusAlerts)); err != nil {
		return 0, 0, err
	}
	return opened, int(t.RowsAffected()), tx.Commit(ctx)
}

// AntivirusAlerts: os do parque, os abertos primeiro, do mais novo para o mais antigo. O que espera a confirmação não vem.
func (p *Postgres) AntivirusAlerts(ctx context.Context, f AntivirusFilter) ([]AntivirusAlert, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT a.id, a.machine_id, a.kind, a.detail, a.first_at, a.seen_at, a.opened_at, a.closed_at, a.fixed, a.ack_by, a.ack_note, a.ack_at
		FROM antivirus_alerts a JOIN machines m ON m.id = a.machine_id
		WHERE m.retired_at IS NULL AND a.opened_at IS NOT NULL AND (a.closed_at IS NULL OR NOT $1) AND ($2::timestamptz IS NULL OR a.closed_at >= $2)
		ORDER BY (a.closed_at IS NULL) DESC, a.opened_at DESC, a.id DESC LIMIT $3`, f.Open, nullTime(f.ClosedSince), limitOr(f.Limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (a AntivirusAlert, err error) {
		err = r.Scan(&a.ID, &a.MachineID, &a.Kind, &a.Detail, &a.Since, &a.SeenAt, &a.OpenedAt, &a.ClosedAt, &a.Fixed, &a.AckBy, &a.AckNote, &a.AckAt)
		a.Since, a.SeenAt, a.OpenedAt, a.ClosedAt, a.AckAt = a.Since.UTC(), a.SeenAt.UTC(), a.OpenedAt.UTC(), utc(a.ClosedAt), utc(a.AckAt)
		return a, err
	})
}

// AntivirusCounts: os abertos e, entre eles, os ainda não reconhecidos.
func (p *Postgres) AntivirusCounts(ctx context.Context) (open, unacked int, err error) {
	err = p.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE a.ack_at IS NULL) FROM antivirus_alerts a JOIN machines m ON m.id = a.machine_id
		WHERE m.retired_at IS NULL AND a.opened_at IS NOT NULL AND a.closed_at IS NULL`).Scan(&open, &unacked)
	return open, unacked, err
}

// AckAntivirusAlerts reconhece os abertos e ainda não reconhecidos entre os ids. Devolve quantos mudaram.
func (p *Postgres) AckAntivirusAlerts(ctx context.Context, ids []int64, by, note string, at time.Time) (int, error) {
	t, err := p.pool.Exec(ctx, `UPDATE antivirus_alerts SET ack_by = $2, ack_note = $3, ack_at = $4
		WHERE id = ANY($1) AND opened_at IS NOT NULL AND closed_at IS NULL AND ack_at IS NULL`, ids, by, note, at)
	return int(t.RowsAffected()), err
}

// SoftwareNamed: entre estes computadores, os que têm no inventário um programa com um dos pedaços no nome (minúsculos), e o nome de um deles.
func (p *Postgres) SoftwareNamed(ctx context.Context, machines, pieces []string) (map[string]string, error) {
	like := make([]string, len(pieces))
	for i, s := range pieces {
		like[i] = "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
	}
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, min(s->>'name') FROM machines m JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(i.report->'software') = 'array' THEN i.report->'software' ELSE '[]'::jsonb END) s
		WHERE m.id = ANY($1) AND lower(s->>'name') LIKE ANY($2) GROUP BY m.id`, machines, like)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	var id, name string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error { out[id] = name; return nil })
	return out, err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) ServiceReadings(context.Context) ([]ServiceReading, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []ServiceReading
	for id, mm := range m.machines {
		if !mm.retiredAt.IsZero() {
			continue
		}
		r := ServiceReading{MachineID: id}
		if mm.state != nil {
			r.Services, r.At = mm.state.Services, utc(&mm.stateAt)
		}
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b ServiceReading) int { return strings.Compare(a.MachineID, b.MachineID) })
	return out, nil
}

func (m *Memory) activeMachine(id string) bool {
	mm := m.machines[id]
	return mm != nil && mm.retiredAt.IsZero()
}

func (m *Memory) SaveAntivirusCheck(_ context.Context, found []AntivirusFinding, fixed, out []string, now time.Time, confirm time.Duration) (opened, closed int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, f := range found {
		if !m.activeMachine(f.MachineID) {
			continue
		}
		i := slices.IndexFunc(m.antivirus, func(a AntivirusAlert) bool { return a.MachineID == f.MachineID && a.ClosedAt == nil })
		if i < 0 {
			m.antivirusID++
			m.antivirus = append(m.antivirus, AntivirusAlert{ID: m.antivirusID, MachineID: f.MachineID, Kind: f.Kind, Detail: texto.Clean(f.Detail), Since: f.At.UTC(), SeenAt: f.At.UTC()})
			continue
		}
		a := &m.antivirus[i]
		a.Kind, a.Detail = f.Kind, texto.Clean(f.Detail)
		if f.At.After(a.SeenAt) {
			a.SeenAt = f.At.UTC()
		}
		if a.OpenedAt.IsZero() && f.At.Sub(a.Since) >= confirm {
			a.OpenedAt = now.UTC()
			opened++
		}
	}
	m.antivirus = slices.DeleteFunc(m.antivirus, func(a AntivirusAlert) bool {
		over := slices.Contains(fixed, a.MachineID) || slices.Contains(out, a.MachineID) || !m.activeMachine(a.MachineID)
		return a.ClosedAt == nil && a.OpenedAt.IsZero() && over || a.ClosedAt != nil && a.ClosedAt.Before(now.Add(-keepAntivirusAlerts))
	})
	for i := range m.antivirus {
		a := &m.antivirus[i]
		back := slices.Contains(fixed, a.MachineID)
		if a.ClosedAt == nil && (back || slices.Contains(out, a.MachineID) || !m.activeMachine(a.MachineID)) {
			a.ClosedAt, a.Fixed = utc(&now), back
			closed++
		}
	}
	return opened, closed, nil
}

func (m *Memory) AntivirusAlerts(_ context.Context, f AntivirusFilter) ([]AntivirusAlert, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []AntivirusAlert{}
	for _, a := range m.antivirus {
		if !m.activeMachine(a.MachineID) || a.OpenedAt.IsZero() || f.Open && a.ClosedAt != nil || !f.ClosedSince.IsZero() && (a.ClosedAt == nil || a.ClosedAt.Before(f.ClosedSince)) {
			continue
		}
		out = append(out, a)
	}
	slices.SortFunc(out, func(a, b AntivirusAlert) int {
		if (a.ClosedAt == nil) != (b.ClosedAt == nil) {
			if a.ClosedAt == nil {
				return -1
			}
			return 1
		}
		if c := b.OpenedAt.Compare(a.OpenedAt); c != 0 {
			return c
		}
		return int(b.ID - a.ID)
	})
	return out[:min(len(out), limitOr(f.Limit, 200))], nil
}

func (m *Memory) AntivirusCounts(ctx context.Context) (open, unacked int, err error) {
	l, err := m.AntivirusAlerts(ctx, AntivirusFilter{Open: true, Limit: 1 << 30})
	for _, a := range l {
		open++
		if a.AckAt == nil {
			unacked++
		}
	}
	return open, unacked, err
}

func (m *Memory) AckAntivirusAlerts(_ context.Context, ids []int64, by, note string, at time.Time) (n int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.antivirus {
		a := &m.antivirus[i]
		if slices.Contains(ids, a.ID) && !a.OpenedAt.IsZero() && a.ClosedAt == nil && a.AckAt == nil {
			a.AckBy, a.AckNote, a.AckAt = by, note, utc(&at)
			n++
		}
	}
	return n, nil
}

func (m *Memory) SoftwareNamed(_ context.Context, machines, pieces []string) (map[string]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]string{}
	for _, id := range machines {
		mm := m.machines[id]
		if mm == nil || mm.inventory == nil {
			continue
		}
		for _, s := range mm.inventory.Software {
			hit := slices.ContainsFunc(pieces, func(p string) bool { return strings.Contains(strings.ToLower(s.Name), p) })
			if old, ok := out[id]; hit && (!ok || s.Name < old) {
				out[id] = s.Name
			}
		}
	}
	return out, nil
}
