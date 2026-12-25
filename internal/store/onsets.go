package store

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
)

// CrashOnset: quando uma queda começou num computador (migração 0146, docs/lentidao.md).
type CrashOnset struct {
	MachineID string
	Kind      string // protocol.DiagCrashApp (fechou ou travou), DiagCrashSystem ou DiagCrashDriver
	Name      string // o programa, em minúsculas; vazio nos outros
	Label     string // como o sistema escreve: o programa, ou o código da tela azul
	Version   string
	First     time.Time // zero: já caía quando o patchd começou a anotar
	Last      time.Time
}

const (
	// onsetQuiet: sem cair por esse tempo, a próxima vez é um começo novo.
	onsetQuiet = 30 * 24 * time.Hour
	onsetKeep  = 60 * 24 * time.Hour
)

// crashStarts: as quedas da leitura que contam, uma por programa. Falta de energia, disco e calor não vêm de uma atualização.
func crashStarts(m MachineExperience) []CrashOnset {
	var out []CrashOnset
	for _, c := range m.Data.Crashes {
		if c.Last.After(m.SeenAt) { // o relógio dele está adiantado
			c.Last = m.SeenAt
		}
		o := CrashOnset{MachineID: m.MachineID, Kind: c.Kind, Label: c.Name, Version: c.Version, Last: c.Last.UTC()}
		switch c.Kind {
		case protocol.DiagCrashApp, protocol.DiagCrashHang:
			o.Kind, o.Name = protocol.DiagCrashApp, strings.ToLower(c.Name)
			if c.Name == "" {
				continue
			}
		case protocol.DiagCrashSystem, protocol.DiagCrashDriver:
		default:
			continue
		}
		i := slices.IndexFunc(out, func(x CrashOnset) bool { return x.Kind == o.Kind && x.Name == o.Name })
		switch {
		case i < 0:
			out = append(out, o)
		case o.Last.After(out[i].Last):
			out[i] = o
		}
	}
	return out
}

// startedAt: quando a queda c começou, sabendo a anotação anterior (nil: nenhuma) e se este computador já tinha mandado uma leitura.
func startedAt(c CrashOnset, before *CrashOnset, known bool) time.Time {
	switch {
	case before == nil && !known: // a primeira leitura dele traz os últimos 7 dias: não dá para dizer quando começou
		return time.Time{}
	case before == nil || c.Last.Sub(before.Last) > onsetQuiet:
		return c.Last
	}
	return before.First
}

func (p *Postgres) saveOnsets(ctx context.Context, m MachineExperience, known bool) error {
	starts := crashStarts(m)
	if len(starts) > 0 {
		rows, err := p.pool.Query(ctx, `SELECT machine_id, kind, name, label, version, first_at, last_at FROM crash_onsets WHERE machine_id = $1`, m.MachineID)
		old, err := collectOnsets(rows, err)
		if err != nil {
			return err
		}
		for _, c := range starts {
			var before *CrashOnset
			if i := slices.IndexFunc(old, func(x CrashOnset) bool { return x.Kind == c.Kind && x.Name == c.Name }); i >= 0 {
				before = &old[i]
			}
			if before != nil && !c.Last.After(before.Last) {
				continue
			}
			var first *time.Time
			if at := startedAt(c, before, known); !at.IsZero() {
				first = &at
			}
			if _, err := p.pool.Exec(ctx, `INSERT INTO crash_onsets (machine_id, kind, name, label, version, first_at, last_at) VALUES ($1, $2, $3, $4, $5, $6, $7)
				ON CONFLICT (machine_id, kind, name) DO UPDATE SET label = excluded.label, version = excluded.version, first_at = excluded.first_at, last_at = excluded.last_at`,
				m.MachineID, c.Kind, c.Name, c.Label, c.Version, first, c.Last); err != nil {
				return err
			}
		}
	}
	_, err := p.pool.Exec(ctx, `DELETE FROM crash_onsets WHERE machine_id = $1 AND last_at < $2`, m.MachineID, m.SeenAt.Add(-onsetKeep))
	return err
}

func collectOnsets(rows pgx.Rows, err error) ([]CrashOnset, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o CrashOnset, err error) {
		var first *time.Time
		err = r.Scan(&o.MachineID, &o.Kind, &o.Name, &o.Label, &o.Version, &first, &o.Last)
		if o.Last = o.Last.UTC(); first != nil {
			o.First = first.UTC()
		}
		return o, err
	})
}

// CrashOnsets: as quedas do parque (sem os aposentados) que aconteceram desde since.
func (p *Postgres) CrashOnsets(ctx context.Context, since time.Time) ([]CrashOnset, error) {
	return collectOnsets(p.pool.Query(ctx, `
		SELECT o.machine_id, o.kind, o.name, o.label, o.version, o.first_at, o.last_at FROM crash_onsets o JOIN machines m ON m.id = o.machine_id
		WHERE m.retired_at IS NULL AND o.last_at >= $1 ORDER BY o.machine_id, o.kind, o.name`, since))
}

// InstalledUpdate: uma atualização que terminou bem num computador, pedida pelo patchd (Type e Payload) ou anotada pelo próprio sistema (Entry).
type InstalledUpdate struct {
	MachineID string
	At        time.Time
	Type      string // o tipo do job
	Payload   string
	Entry     *protocol.UpdateHistoryEntry
}

// updateJobs: os jobs que atualizam alguma coisa.
var updateJobs = []string{jobs.TypeUpdate, jobs.TypeWinUpdate, jobs.TypeMacUpdate, jobs.TypeThirdParty}

// InstalledUpdates: o que foi instalado no parque desde since: os jobs concluídos, de qualquer autor, e o histórico que o Windows e o macOS
// mandam em cada busca, que tem também o que não passou pelo patchd (o driver que o Windows Update trouxe).
func (p *Postgres) InstalledUpdates(ctx context.Context, since time.Time) ([]InstalledUpdate, error) {
	rows, err := p.pool.Query(ctx, `SELECT j.machine_id, j.finished_at, j.type, j.payload FROM jobs j JOIN machines m ON m.id = j.machine_id
		WHERE m.retired_at IS NULL AND j.state = 'concluido' AND j.type = ANY($1) AND j.finished_at >= $2 ORDER BY j.id`, updateJobs, since)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (u InstalledUpdate, err error) {
		err = r.Scan(&u.MachineID, &u.At, &u.Type, &u.Payload)
		u.At = u.At.UTC()
		return u, err
	})
	if err != nil {
		return nil, err
	}
	rows, err = p.pool.Query(ctx, `SELECT m.id, h FROM machines m JOIN scan_reports s ON s.id = m.current_scan_id,
		jsonb_array_elements(CASE jsonb_typeof(s.report->'history') WHEN 'array' THEN s.report->'history' ELSE '[]' END) h
		WHERE m.retired_at IS NULL AND h->>'operation' = 'install' AND h->>'result' LIKE 'succeeded%' AND h->>'date' >= $1`, since.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	seen, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (u InstalledUpdate, err error) {
		var raw []byte
		if err = r.Scan(&u.MachineID, &raw); err != nil {
			return u, err
		}
		u.Entry = new(protocol.UpdateHistoryEntry)
		err = json.Unmarshal(raw, u.Entry)
		u.At = u.Entry.Date.UTC()
		return u, err
	})
	return append(out, seen...), err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) saveOnsets(x MachineExperience, known bool) {
	if m.onsets == nil {
		m.onsets = map[string][]CrashOnset{}
	}
	list := m.onsets[x.MachineID]
	for _, c := range crashStarts(x) {
		i := slices.IndexFunc(list, func(o CrashOnset) bool { return o.Kind == c.Kind && o.Name == c.Name })
		if i < 0 {
			c.First = startedAt(c, nil, known)
			list = append(list, c)
		} else if c.Last.After(list[i].Last) {
			c.First = startedAt(c, &list[i], known)
			list[i] = c
		}
	}
	m.onsets[x.MachineID] = slices.DeleteFunc(list, func(o CrashOnset) bool { return o.Last.Before(x.SeenAt.Add(-onsetKeep)) })
}

func (m *Memory) CrashOnsets(_ context.Context, since time.Time) ([]CrashOnset, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []CrashOnset
	for id, list := range m.onsets {
		if mm := m.machines[id]; mm == nil || !mm.retiredAt.IsZero() {
			continue
		}
		for _, o := range list {
			if !o.Last.Before(since) {
				out = append(out, o)
			}
		}
	}
	slices.SortFunc(out, func(a, b CrashOnset) int {
		return cmp.Or(cmp.Compare(a.MachineID, b.MachineID), cmp.Compare(a.Kind, b.Kind), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

func (m *Memory) InstalledUpdates(_ context.Context, since time.Time) ([]InstalledUpdate, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []InstalledUpdate
	for _, j := range m.jobs {
		if mm := m.machines[j.MachineID]; j.State == jobs.StateDone && slices.Contains(updateJobs, j.Type) && j.FinishedAt != nil && !j.FinishedAt.Before(since) && mm != nil && mm.retiredAt.IsZero() {
			out = append(out, InstalledUpdate{MachineID: j.MachineID, At: j.FinishedAt.UTC(), Type: j.Type, Payload: j.signed.Payload})
		}
	}
	for id, mm := range m.machines {
		if mm.scan == nil || !mm.retiredAt.IsZero() {
			continue
		}
		for _, h := range mm.scan.History {
			if h.Operation == "install" && strings.HasPrefix(h.Result, "succeeded") && h.Date.UTC().Format("2006-01-02") >= since.UTC().Format("2006-01-02") {
				out = append(out, InstalledUpdate{MachineID: id, At: h.Date.UTC(), Entry: &h})
			}
		}
	}
	return out, nil
}
