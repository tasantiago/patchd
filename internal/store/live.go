package store

import (
	"cmp"
	"context"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/jobs"
)

// Agregados do parque para os dashboards ao vivo (Fase 8 do PLANO, D2). Consultas curtas, com
// índice (perf_samples.at, jobs.created_at) ou sobre a tabela de máquinas (uma linha por
// máquina); a página guarda o resultado por alguns segundos (D5).

// LiveFleet: as máquinas do parque (sem as aposentadas) e quantas falaram dentro da janela do
// "agora" (o intervalo de check-in, com folga: quem decide é o painel); os jobs em aberto.
type LiveFleet struct {
	Total, SeenNow int
	JobsRunning    int // entregues, ainda sem resultado
	JobsPending    int // esperando a entrega
}

// LivePerfPoint: um minuto do parque: quantas máquinas mandaram amostra e as médias.
type LivePerfPoint struct {
	At       time.Time
	Machines int
	CPU, Mem float64
}

// LiveLatest: a amostra mais recente de cada máquina desde um instante; MinDisk é o menor
// espaço livre entre os volumes (-1: sem volume na amostra).
type LiveLatest struct {
	MachineID string
	At        time.Time
	CPU, Mem  float64
	MinDisk   float64
}

// LiveJobsHour: os jobs que terminaram numa hora, concluídos e com falha (falhou, rejeitado
// ou expirado).
type LiveJobsHour struct {
	Hour         time.Time
	Done, Failed int
}

// liveJobWindow: os jobs vistos na série por hora e na lista dos terminados são os criados
// nesta janela antes do início (o índice jobs_created_idx). Um job pode começar até MaxTTL
// depois de criado (NotBefore), ter mais MaxTTL de prazo e, entregue, mais ResultGrace para o
// resultado: termina até uns 14 dias depois de criado. Com 7 dias (antes do B9j), o job de
// janela marcada para a semana seguinte sumia da contagem quando terminava.
const liveJobWindow = 2*jobs.MaxTTL + 24*time.Hour

func (p *Postgres) LiveFleet(ctx context.Context, now time.Time, window time.Duration) (LiveFleet, error) {
	var f LiveFleet
	err := p.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE retired_at IS NULL),
		       count(*) FILTER (WHERE retired_at IS NULL AND last_seen_at >= $1),
		       (SELECT count(*) FROM jobs WHERE state = 'entregue'),
		       (SELECT count(*) FROM jobs WHERE state = 'pendente')
		FROM machines`, now.Add(-window)).Scan(&f.Total, &f.SeenNow, &f.JobsRunning, &f.JobsPending)
	return f, err
}

func (p *Postgres) LivePerfSeries(ctx context.Context, since time.Time) ([]LivePerfPoint, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT date_trunc('minute', at), count(DISTINCT machine_id), avg(cpu), avg(mem)
		FROM perf_samples WHERE at >= $1
		GROUP BY 1 ORDER BY 1`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LivePerfPoint
	for rows.Next() {
		var pt LivePerfPoint
		if err := rows.Scan(&pt.At, &pt.Machines, &pt.CPU, &pt.Mem); err != nil {
			return nil, err
		}
		pt.At = pt.At.UTC()
		out = append(out, pt)
	}
	return out, rows.Err()
}

// LivePerfLatest: a medida mais recente de cada máquina do parque desde since. Uma busca por
// máquina, pela chave (machine_id, at) de trás para frente: com a janela do intervalo de
// check-in (71 min no padrão), ordenar todas as amostras da janela custava três vezes mais.
func (p *Postgres) LivePerfLatest(ctx context.Context, since time.Time) ([]LiveLatest, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, s.at, s.cpu, s.mem,
		       coalesce((SELECT min(v::float8) FROM jsonb_each_text(s.disks) AS d(k, v)), -1)
		FROM machines m
		CROSS JOIN LATERAL (
			SELECT at, cpu, mem, disks FROM perf_samples
			WHERE machine_id = m.id AND at >= $1
			ORDER BY at DESC LIMIT 1) s
		WHERE m.retired_at IS NULL
		ORDER BY m.id`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LiveLatest
	for rows.Next() {
		var l LiveLatest
		if err := rows.Scan(&l.MachineID, &l.At, &l.CPU, &l.Mem, &l.MinDisk); err != nil {
			return nil, err
		}
		l.At = l.At.UTC()
		out = append(out, l)
	}
	return out, rows.Err()
}

func (p *Postgres) LiveJobsPerHour(ctx context.Context, since time.Time) ([]LiveJobsHour, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT date_trunc('hour', finished_at AT TIME ZONE 'UTC') AT TIME ZONE 'UTC',
		       count(*) FILTER (WHERE state = 'concluido'),
		       count(*) FILTER (WHERE state IN ('falhou', 'rejeitado', 'expirado'))
		FROM jobs
		WHERE created_at >= $2 AND finished_at >= $1
		GROUP BY 1 ORDER BY 1`, since, since.Add(-liveJobWindow))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LiveJobsHour
	for rows.Next() {
		var h LiveJobsHour
		if err := rows.Scan(&h.Hour, &h.Done, &h.Failed); err != nil {
			return nil, err
		}
		h.Hour = h.Hour.UTC()
		out = append(out, h)
	}
	return out, rows.Err()
}

// LiveJobsFinished: os jobs terminados desde since, do mais recente para o mais velho, no
// máximo limit (a lista "acabaram de terminar" do Ao vivo). Como em LiveJobsPerHour, o
// created_at limita a busca ao índice (liveJobWindow).
func (p *Postgres) LiveJobsFinished(ctx context.Context, since time.Time, limit int) ([]JobRow, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, machine_id, type, state, created_by, created_at, not_before, not_after, delivered_at, finished_at, detail
		FROM jobs
		WHERE created_at >= $2 AND finished_at >= $1
		ORDER BY finished_at DESC, id DESC LIMIT $3`, since, since.Add(-liveJobWindow), limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (JobRow, error) {
		var j JobRow
		err := r.Scan(&j.ID, &j.MachineID, &j.Type, &j.State, &j.CreatedBy, &j.CreatedAt, &j.NotBefore, &j.NotAfter, &j.DeliveredAt, &j.FinishedAt, &j.Detail)
		j.CreatedAt, j.NotAfter, j.DeliveredAt, j.FinishedAt = j.CreatedAt.UTC(), j.NotAfter.UTC(), utc(j.DeliveredAt), utc(j.FinishedAt)
		j.NotBefore = utc(j.NotBefore)
		return j, err
	})
}

// Memória.

func (m *Memory) LiveFleet(ctx context.Context, now time.Time, window time.Duration) (LiveFleet, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var f LiveFleet
	for _, mm := range m.machines {
		if !mm.retiredAt.IsZero() {
			continue
		}
		f.Total++
		if !mm.lastSeenAt.Before(now.Add(-window)) {
			f.SeenNow++
		}
	}
	for _, j := range m.jobs {
		switch j.State {
		case "entregue":
			f.JobsRunning++
		case "pendente":
			f.JobsPending++
		}
	}
	return f, nil
}

func (m *Memory) LivePerfSeries(ctx context.Context, since time.Time) ([]LivePerfPoint, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	type acc struct {
		machines map[string]bool
		cpu, mem float64
		n        int
	}
	byMin := map[time.Time]*acc{}
	for id, list := range m.perf().samples {
		for _, s := range list {
			if s.At.Before(since) {
				continue
			}
			k := s.At.UTC().Truncate(time.Minute)
			a := byMin[k]
			if a == nil {
				a = &acc{machines: map[string]bool{}}
				byMin[k] = a
			}
			a.machines[id] = true
			a.cpu, a.mem, a.n = a.cpu+s.CPU, a.mem+s.Mem, a.n+1
		}
	}
	out := make([]LivePerfPoint, 0, len(byMin))
	for k, a := range byMin {
		out = append(out, LivePerfPoint{At: k, Machines: len(a.machines), CPU: a.cpu / float64(a.n), Mem: a.mem / float64(a.n)})
	}
	slices.SortFunc(out, func(x, y LivePerfPoint) int { return x.At.Compare(y.At) })
	return out, nil
}

func (m *Memory) LivePerfLatest(ctx context.Context, since time.Time) ([]LiveLatest, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []LiveLatest
	for id, list := range m.perf().samples {
		if mm := m.machines[id]; mm == nil || !mm.retiredAt.IsZero() || len(list) == 0 {
			continue
		}
		s := list[len(list)-1]
		if s.At.Before(since) {
			continue
		}
		l := LiveLatest{MachineID: id, At: s.At.UTC(), CPU: s.CPU, Mem: s.Mem, MinDisk: -1}
		for _, v := range s.Disks {
			if l.MinDisk < 0 || v < l.MinDisk {
				l.MinDisk = v
			}
		}
		out = append(out, l)
	}
	slices.SortFunc(out, func(x, y LiveLatest) int {
		if x.MachineID < y.MachineID {
			return -1
		}
		if x.MachineID > y.MachineID {
			return 1
		}
		return 0
	})
	return out, nil
}

func (m *Memory) LiveJobsPerHour(ctx context.Context, since time.Time) ([]LiveJobsHour, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	byHour := map[time.Time]*LiveJobsHour{}
	for _, j := range m.jobs {
		if j.FinishedAt == nil || j.FinishedAt.Before(since) || j.CreatedAt.Before(since.Add(-liveJobWindow)) {
			continue
		}
		k := j.FinishedAt.UTC().Truncate(time.Hour)
		h := byHour[k]
		if h == nil {
			h = &LiveJobsHour{Hour: k}
			byHour[k] = h
		}
		switch j.State {
		case "concluido":
			h.Done++
		case "falhou", "rejeitado", "expirado":
			h.Failed++
		}
	}
	out := make([]LiveJobsHour, 0, len(byHour))
	for _, h := range byHour {
		out = append(out, *h)
	}
	slices.SortFunc(out, func(x, y LiveJobsHour) int { return x.Hour.Compare(y.Hour) })
	return out, nil
}

// LiveAvg: a média de uma medida das amostras mais recentes (NaN sem amostra).
func LiveAvg(l []LiveLatest, f func(LiveLatest) float64) float64 {
	if len(l) == 0 {
		return math.NaN()
	}
	t := 0.0
	for _, x := range l {
		t += f(x)
	}
	return t / float64(len(l))
}

func (m *Memory) LiveJobsFinished(ctx context.Context, since time.Time, limit int) ([]JobRow, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []JobRow
	for _, j := range m.jobs {
		if j.FinishedAt != nil && !j.FinishedAt.Before(since) {
			out = append(out, j.JobRow)
		}
	}
	slices.SortFunc(out, func(x, y JobRow) int { return cmp.Or(y.FinishedAt.Compare(*x.FinishedAt), cmp.Compare(y.ID, x.ID)) })
	return out[:min(limit, len(out))], nil
}
