package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// MachinePerson: em quantos dias uma conta usou um computador (migração 0120,
// docs/computador-novo.md).
type MachinePerson struct {
	MachineID   string
	Days        int
	First, Last time.Time // dias, em UTC
	// Top: os dias de quem mais usou este computador (igual a Days: é a própria conta).
	Top int
}

// PeopleRetention: depois de tanto tempo sem usar o computador, a linha sai.
const PeopleRetention = 180 * 24 * time.Hour

func dayOf(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

// NoteMachinePeople soma o dia de hoje às contas que usam a máquina. Mais de uma vez no mesmo dia
// conta uma. accounts: já em minúsculas.
func (p *Postgres) NoteMachinePeople(ctx context.Context, machineID string, accounts []string, now time.Time) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO machine_people AS mp (machine_id, account, days, first_day, last_day)
		SELECT $1, a, 1, $3::date, $3::date FROM unnest($2::text[]) a
		ON CONFLICT (machine_id, account) DO UPDATE SET days = mp.days + 1, last_day = excluded.last_day WHERE mp.last_day < excluded.last_day`,
		machineID, accounts, dayOf(now))
	return err
}

// MachinesOfAccount: os computadores que a conta usou, do uso mais novo ao mais antigo.
func (p *Postgres) MachinesOfAccount(ctx context.Context, account string) ([]MachinePerson, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.machine_id, m.days, m.first_day, m.last_day, (SELECT max(o.days) FROM machine_people o WHERE o.machine_id = m.machine_id)
		FROM machine_people m WHERE m.account = $1 ORDER BY m.last_day DESC, m.days DESC, m.machine_id LIMIT 50`, strings.ToLower(account))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x MachinePerson, err error) {
		err = r.Scan(&x.MachineID, &x.Days, &x.First, &x.Last, &x.Top)
		x.First, x.Last = x.First.UTC(), x.Last.UTC()
		return x, err
	})
}

type memPerson struct {
	machine, account string
	days             int
	first, last      time.Time
}

func (m *Memory) NoteMachinePeople(_ context.Context, machineID string, accounts []string, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	day := dayOf(now)
	for _, a := range accounts {
		i := slices.IndexFunc(m.people, func(x memPerson) bool { return x.machine == machineID && x.account == a })
		if i < 0 {
			m.people = append(m.people, memPerson{machineID, a, 1, day, day})
		} else if m.people[i].last.Before(day) {
			m.people[i].days, m.people[i].last = m.people[i].days+1, day
		}
	}
	return nil
}

func (m *Memory) MachinesOfAccount(_ context.Context, account string) ([]MachinePerson, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []MachinePerson{}
	for _, x := range m.people {
		if x.account != strings.ToLower(account) {
			continue
		}
		top := 0
		for _, o := range m.people {
			if o.machine == x.machine {
				top = max(top, o.days)
			}
		}
		out = append(out, MachinePerson{MachineID: x.machine, Days: x.days, First: x.first, Last: x.last, Top: top})
	}
	slices.SortStableFunc(out, func(a, b MachinePerson) int { return b.Last.Compare(a.Last) })
	return out, nil
}

// mergePeople soma os dias do registro antigo aos do novo, com a trava já pega.
func (m *Memory) mergePeople(source, target string) {
	var keep []memPerson
	for _, x := range m.people {
		if x.machine != source {
			keep = append(keep, x)
		}
	}
	for _, x := range m.people {
		if x.machine != source {
			continue
		}
		i := slices.IndexFunc(keep, func(o memPerson) bool { return o.machine == target && o.account == x.account })
		if i < 0 {
			x.machine = target
			keep = append(keep, x)
			continue
		}
		keep[i].days += x.days
		if x.first.Before(keep[i].first) {
			keep[i].first = x.first
		}
		if x.last.After(keep[i].last) {
			keep[i].last = x.last
		}
	}
	m.people = keep
}
