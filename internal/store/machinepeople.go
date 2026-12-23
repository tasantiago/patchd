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

// PersonSeen é quem está usando um computador: a conta, já em minúsculas, e o nome que o sistema mostra
// (vazio: não se sabe).
type PersonSeen struct{ Account, Name string }

// maxPersonName: o nome guardado (migração 0134).
const maxPersonName = 200

func personName(s string) string {
	if r := []rune(s); len(r) > maxPersonName {
		return string(r[:maxPersonName])
	}
	return s
}

// NoteMachinePeople soma o dia de hoje às pessoas que usam a máquina. Mais de uma vez no mesmo dia conta uma,
// mas o nome novo entra na hora.
func (p *Postgres) NoteMachinePeople(ctx context.Context, machineID string, people []PersonSeen, now time.Time) error {
	accounts, names := make([]string, len(people)), make([]string, len(people))
	for i, x := range people {
		accounts[i], names[i] = x.Account, personName(x.Name)
	}
	_, err := p.pool.Exec(ctx, `
		INSERT INTO machine_people AS mp (machine_id, account, name, days, first_day, last_day)
		SELECT $1, a, n, 1, $4::date, $4::date FROM unnest($2::text[], $3::text[]) u(a, n)
		ON CONFLICT (machine_id, account) DO UPDATE SET days = mp.days + (mp.last_day < excluded.last_day)::int, last_day = greatest(mp.last_day, excluded.last_day),
			name = CASE WHEN excluded.name = '' THEN mp.name ELSE excluded.name END
		WHERE mp.last_day < excluded.last_day OR excluded.name <> '' AND excluded.name <> mp.name`,
		machineID, accounts, names, dayOf(now))
	return err
}

// Person é alguém que usou um computador nos últimos 180 dias, para a busca de quem atende
// (docs/quem-ligou.md).
type Person struct {
	Account  string // em minúsculas
	Name     string // o mais novo que se viu; vazio: não se sabe
	Machines int
	Last     time.Time // dia, em UTC
}

// People: todas as pessoas, pela conta.
func (p *Postgres) People(ctx context.Context) ([]Person, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT account, coalesce((array_agg(name ORDER BY last_day DESC, machine_id) FILTER (WHERE name <> ''))[1], ''), count(*), max(last_day)
		FROM machine_people GROUP BY account ORDER BY account`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (x Person, err error) {
		err = r.Scan(&x.Account, &x.Name, &x.Machines, &x.Last)
		x.Last = x.Last.UTC()
		return x, err
	})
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
	machine, account, name string
	days                   int
	first, last            time.Time
}

func (m *Memory) NoteMachinePeople(_ context.Context, machineID string, people []PersonSeen, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	day := dayOf(now)
	for _, p := range people {
		i := slices.IndexFunc(m.people, func(x memPerson) bool { return x.machine == machineID && x.account == p.Account })
		if i < 0 {
			m.people = append(m.people, memPerson{machineID, p.Account, personName(p.Name), 1, day, day})
			continue
		}
		if m.people[i].last.Before(day) {
			m.people[i].days, m.people[i].last = m.people[i].days+1, day
		}
		if p.Name != "" {
			m.people[i].name = personName(p.Name)
		}
	}
	return nil
}

func (m *Memory) People(context.Context) ([]Person, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	at, named := map[string]*Person{}, map[string]time.Time{}
	out := []Person{}
	for _, x := range m.people {
		p := at[x.account]
		if p == nil {
			p = &Person{Account: x.account}
			at[x.account] = p
		}
		p.Machines++
		if x.last.After(p.Last) {
			p.Last = x.last
		}
		if x.name != "" && (p.Name == "" || x.last.After(named[x.account])) {
			p.Name, named[x.account] = x.name, x.last
		}
	}
	for _, p := range at {
		out = append(out, *p)
	}
	slices.SortFunc(out, func(a, b Person) int { return strings.Compare(a.Account, b.Account) })
	return out, nil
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
		if keep[i].name == "" {
			keep[i].name = x.name
		}
		if x.first.Before(keep[i].first) {
			keep[i].first = x.first
		}
		if x.last.After(keep[i].last) {
			keep[i].last = x.last
		}
	}
	m.people = keep
}
