package store

import (
	"context"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/jobs"
)

// O que o relatório do mês conta (docs/relatorio-do-mes.md): somado no banco, sem ler linha por linha.

// JobTally: quantos jobs de um tipo terminaram num estado. Self: pedidos por quem usa o computador, na Central.
type JobTally struct {
	Type, State string
	Self        bool
	N           int
}

// JobTallies soma os jobs encerrados em [from, to).
func (p *Postgres) JobTallies(ctx context.Context, from, to time.Time) ([]JobTally, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT type, state, starts_with(created_by, '`+SelfServiceAuthorPrefix+`') AS self, count(*) FROM jobs
		WHERE finished_at >= $1 AND finished_at < $2 GROUP BY 1, 2, 3 ORDER BY 1, 2, 3`, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[JobTally])
}

// JobsEnded lista os jobs que terminaram num destes estados em [from, to), do último para o primeiro: as linhas que a JobTallies conta.
func (p *Postgres) JobsEnded(ctx context.Context, states []string, from, to time.Time) ([]JobRow, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+jobRowCols+` FROM jobs WHERE finished_at >= $1 AND finished_at < $2 AND state = ANY($3) ORDER BY finished_at DESC, id DESC`, from, to, states)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanJobRow)
}

// MachinesDone: em quantos computadores algum job destes tipos foi concluído em [from, to).
func (p *Postgres) MachinesDone(ctx context.Context, types []string, from, to time.Time) (n int, err error) {
	err = p.pool.QueryRow(ctx, `
		SELECT count(DISTINCT machine_id) FROM jobs WHERE finished_at >= $1 AND finished_at < $2 AND state = 'concluido' AND type = ANY($3)`, from, to, types).Scan(&n)
	return n, err
}

// MachinesRestarting: os computadores que receberam, desde since, a ordem de reiniciar ou desligar. Os tipos vão escritos na consulta para o
// índice parcial (0148) servir.
func (p *Postgres) MachinesRestarting(ctx context.Context, since time.Time) ([]string, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT DISTINCT machine_id FROM jobs WHERE type IN ('reboot', 'desligar') AND delivered_at IS NOT NULL AND delivered_at > $1 ORDER BY 1`, since)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// FleetMoves: os computadores que entraram e os que saíram do parque em [from, to), e quando o primeiro de todos entrou (zero: nenhum).
func (p *Postgres) FleetMoves(ctx context.Context, from, to time.Time) (in, out int, first time.Time, err error) {
	var f *time.Time
	err = p.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE first_seen_at >= $1 AND first_seen_at < $2), count(*) FILTER (WHERE retired_at >= $1 AND retired_at < $2), min(first_seen_at)
		FROM machines`, from, to).Scan(&in, &out, &f)
	if f != nil {
		first = f.UTC()
	}
	return in, out, first, err
}

// --- Memória --------------------------------------------------------------------------------

func within(t, from, to time.Time) bool { return !t.Before(from) && t.Before(to) }

func (m *Memory) JobTallies(_ context.Context, from, to time.Time) ([]JobTally, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	n := map[JobTally]int{}
	for _, j := range m.jobs {
		if j.FinishedAt != nil && within(*j.FinishedAt, from, to) {
			n[JobTally{Type: j.Type, State: j.State, Self: strings.HasPrefix(j.CreatedBy, SelfServiceAuthorPrefix)}]++
		}
	}
	out := []JobTally{}
	for k, v := range n {
		k.N = v
		out = append(out, k)
	}
	slices.SortFunc(out, func(a, b JobTally) int { return strings.Compare(a.key(), b.key()) })
	return out, nil
}

func (m *Memory) JobsEnded(ctx context.Context, states []string, from, to time.Time) ([]JobRow, error) {
	list, err := m.Jobs(ctx, "", math.MaxInt32)
	list = slices.DeleteFunc(list, func(j JobRow) bool {
		return j.FinishedAt == nil || !within(*j.FinishedAt, from, to) || !slices.Contains(states, j.State)
	})
	slices.SortStableFunc(list, func(a, b JobRow) int { return b.FinishedAt.Compare(*a.FinishedAt) })
	return list, err
}

func (t JobTally) key() string {
	k := t.Type + "\x00" + t.State + "\x00"
	if t.Self {
		k += "1"
	}
	return k
}

func (m *Memory) MachinesDone(_ context.Context, types []string, from, to time.Time) (int, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	seen := map[string]bool{}
	for _, j := range m.jobs {
		if j.FinishedAt != nil && within(*j.FinishedAt, from, to) && j.State == "concluido" && slices.Contains(types, j.Type) {
			seen[j.MachineID] = true
		}
	}
	return len(seen), nil
}

func (m *Memory) MachinesRestarting(_ context.Context, since time.Time) ([]string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []string{}
	for _, j := range m.jobs {
		if (j.Type == jobs.TypeReboot || j.Type == jobs.TypeShutdown) && j.DeliveredAt != nil && j.DeliveredAt.After(since) {
			out = append(out, j.MachineID)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

func (m *Memory) FleetMoves(_ context.Context, from, to time.Time) (in, out int, first time.Time, err error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, x := range m.machines {
		if within(x.firstSeenAt, from, to) {
			in++
		}
		if !x.retiredAt.IsZero() && within(x.retiredAt, from, to) {
			out++
		}
		if first.IsZero() || x.firstSeenAt.Before(first) {
			first = x.firstSeenAt.UTC()
		}
	}
	return in, out, first, nil
}
