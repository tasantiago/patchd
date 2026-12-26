package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/texto"
	"github.com/tasantiago/patchd/internal/window"
)

// As campanhas que repetem (docs/campanhas-que-repetem.md).

// ErrNoCampaign: a repetição aponta para um conjunto sem nenhuma campanha.
var ErrNoCampaign = errors.New("a campanha não existe mais")

const repeatCols = `origin_id, kind, days, day, start_min, tz, all_buildings, next_at, note, note_at, set_by, set_at`

func scanRepeat(row pgx.CollectableRow) (campaign.Repeat, error) {
	var r campaign.Repeat
	var days, day int16
	var start int
	var tz string
	if err := row.Scan(&r.OriginID, &r.Kind, &days, &day, &start, &tz, &r.AllBuildings, &r.NextAt, &r.Note, &r.NoteAt, &r.SetBy, &r.SetAt); err != nil {
		return r, err
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		return r, fmt.Errorf("repetição da campanha %d: fuso %q: %w", r.OriginID, tz, err)
	}
	r.Days, r.Day, r.Start, r.Location = window.Days(days)&window.AllDays, int(day), time.Duration(start)*time.Minute, loc // #nosec G115 -- sete bits
	r.NextAt, r.NoteAt, r.SetAt = r.NextAt.UTC(), utc(r.NoteAt), r.SetAt.UTC()
	return r, nil
}

// CampaignRepeats lista as repetições ligadas, da próxima a sair para a mais distante.
func (p *Postgres) CampaignRepeats(ctx context.Context) ([]campaign.Repeat, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+repeatCols+` FROM campaign_repeats ORDER BY next_at, origin_id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanRepeat)
}

// CampaignRepeat devolve a repetição do conjunto da campanha origin.
func (p *Postgres) CampaignRepeat(ctx context.Context, origin int64) (campaign.Repeat, bool, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+repeatCols+` FROM campaign_repeats WHERE origin_id = $1`, origin)
	if err != nil {
		return campaign.Repeat{}, false, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanRepeat)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, false, nil
	}
	return r, err == nil, err
}

// SetCampaignRepeat liga (ou muda) a repetição do conjunto. ErrNoCampaign: ele não existe mais.
func (p *Postgres) SetCampaignRepeat(ctx context.Context, r campaign.Repeat) error {
	if err := r.Validate(); err != nil {
		return err
	}
	tag, err := p.pool.Exec(ctx, `
		INSERT INTO campaign_repeats (origin_id, kind, days, day, start_min, tz, all_buildings, next_at, set_by, set_at)
		SELECT $1::bigint, $2, $3, $4, $5, $6, $7, $8, $9, $10
		WHERE EXISTS (SELECT 1 FROM campaigns WHERE id = $1 OR origin_id = $1)
		ON CONFLICT (origin_id) DO UPDATE SET kind = EXCLUDED.kind, days = EXCLUDED.days, day = EXCLUDED.day, start_min = EXCLUDED.start_min,
			tz = EXCLUDED.tz, all_buildings = EXCLUDED.all_buildings, next_at = EXCLUDED.next_at, set_by = EXCLUDED.set_by, set_at = EXCLUDED.set_at,
			note = '', note_at = NULL`,
		r.OriginID, r.Kind, int16(r.Days), int16(r.Day), int(r.Start/time.Minute), r.Location.String(), r.AllBuildings, r.NextAt, r.SetBy, r.SetAt) // #nosec G115 -- Validate limita o dia
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNoCampaign
	}
	return err
}

// StopCampaignRepeat desliga a repetição. false: não estava ligada.
func (p *Postgres) StopCampaignRepeat(ctx context.Context, origin int64) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM campaign_repeats WHERE origin_id = $1`, origin)
	return tag.RowsAffected() == 1, err
}

// SkipCampaignRepeat: a execução marcada para due não saiu, pelo motivo note, e a próxima é next.
// false: a repetição mudou nesse meio tempo (foi desligada ou remarcada), e nada se grava.
func (p *Postgres) SkipCampaignRepeat(ctx context.Context, origin int64, due, next, at time.Time, note string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE campaign_repeats SET next_at = $3, note = $4, note_at = $5 WHERE origin_id = $1 AND next_at = $2`,
		origin, due, next, texto.Clip(note, campaign.MaxRepeatNote), at)
	return tag.RowsAffected() == 1, err
}

// CreateRepeatedCampaign cria a execução marcada para due (c.OriginID diz o conjunto) e marca a
// próxima, juntas: a mesma data não sai duas vezes, e a repetição desligada no meio não cria nada
// (false).
func (p *Postgres) CreateRepeatedCampaign(ctx context.Context, c campaign.Campaign, targets []campaign.Target, due, next time.Time) (int64, bool, error) {
	if err := validTargets(c, targets); err != nil {
		return 0, false, err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	tag, err := tx.Exec(ctx, `UPDATE campaign_repeats SET next_at = $3, note = '', note_at = NULL WHERE origin_id = $1 AND next_at = $2`, c.OriginID, due, next)
	if err != nil || tag.RowsAffected() != 1 {
		return 0, false, err
	}
	id, err := p.createLocated(ctx, tx, c, targets)
	if err != nil {
		return 0, false, err
	}
	return id, true, tx.Commit(ctx)
}

// LatestRun é a execução mais nova do conjunto: a que dá os dados da próxima.
func (p *Postgres) LatestRun(ctx context.Context, origin int64) (campaign.Campaign, bool, error) {
	c, err := scanCampaign(p.pool.QueryRow(ctx, `SELECT `+campaignCols+` FROM campaigns WHERE id = $1 OR origin_id = $1 ORDER BY id DESC LIMIT 1`, origin))
	if errors.Is(err, pgx.ErrNoRows) {
		return c, false, nil
	}
	return c, err == nil, err
}

// CampaignRuns lista as execuções do conjunto, da mais nova para a mais antiga, com a conta dos jobs.
func (p *Postgres) CampaignRuns(ctx context.Context, origin int64, limit int) ([]campaign.Run, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT c.id, c.state, c.detail, c.created_by, c.created_at, c.archived_at IS NOT NULL,
			(SELECT count(*) FROM campaign_targets t WHERE t.campaign_id = c.id), j.n, j.done, j.failed
		FROM (SELECT * FROM campaigns WHERE id = $1 OR origin_id = $1 ORDER BY id DESC LIMIT $2) c
		CROSS JOIN LATERAL (SELECT count(*) AS n, count(*) FILTER (WHERE state = 'concluido') AS done,
			count(*) FILTER (WHERE state IN ('falhou', 'rejeitado', 'expirado')) AS failed FROM jobs WHERE campaign_id = c.id) j
		ORDER BY c.id DESC`, origin, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (campaign.Run, error) {
		var r campaign.Run
		err := row.Scan(&r.ID, &r.State, &r.Detail, &r.CreatedBy, &r.CreatedAt, &r.Archived, &r.Machines, &r.Jobs, &r.Done, &r.Failed)
		r.CreatedAt = r.CreatedAt.UTC()
		return r, err
	})
}

// --- Memória -------------------------------------------------------------------------

// CampaignRepeats (memória).
func (m *Memory) CampaignRepeats(ctx context.Context) ([]campaign.Repeat, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []campaign.Repeat
	for _, r := range m.campaignRepeats {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b campaign.Repeat) int {
		if c := a.NextAt.Compare(b.NextAt); c != 0 {
			return c
		}
		return int(a.OriginID - b.OriginID)
	})
	return out, nil
}

// CampaignRepeat (memória).
func (m *Memory) CampaignRepeat(ctx context.Context, origin int64) (campaign.Repeat, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	r, ok := m.campaignRepeats[origin]
	return r, ok, nil
}

// SetCampaignRepeat (memória).
func (m *Memory) SetCampaignRepeat(ctx context.Context, r campaign.Repeat) error {
	if err := r.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if !slices.ContainsFunc(m.campaigns, func(c campaign.Campaign) bool { return c.Origin() == r.OriginID }) {
		return ErrNoCampaign
	}
	if m.campaignRepeats == nil {
		m.campaignRepeats = map[int64]campaign.Repeat{}
	}
	r.Note, r.NoteAt = "", nil
	m.campaignRepeats[r.OriginID] = r
	return nil
}

// StopCampaignRepeat (memória).
func (m *Memory) StopCampaignRepeat(ctx context.Context, origin int64) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.campaignRepeats[origin]
	delete(m.campaignRepeats, origin)
	return ok, nil
}

// SkipCampaignRepeat (memória).
func (m *Memory) SkipCampaignRepeat(ctx context.Context, origin int64, due, next, at time.Time, note string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.campaignRepeats[origin]
	if !ok || !r.NextAt.Equal(due) {
		return false, nil
	}
	at = at.UTC()
	r.NextAt, r.Note, r.NoteAt = next, texto.Clip(note, campaign.MaxRepeatNote), &at
	m.campaignRepeats[origin] = r
	return true, nil
}

// CreateRepeatedCampaign (memória).
func (m *Memory) CreateRepeatedCampaign(ctx context.Context, c campaign.Campaign, targets []campaign.Target, due, next time.Time) (int64, bool, error) {
	if err := validTargets(c, targets); err != nil {
		return 0, false, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	r, ok := m.campaignRepeats[c.OriginID]
	if !ok || !r.NextAt.Equal(due) {
		return 0, false, nil
	}
	r.NextAt, r.Note, r.NoteAt = next, "", nil
	m.campaignRepeats[c.OriginID] = r
	return m.createLocatedLocked(c, targets), true, nil
}

// LatestRun (memória).
func (m *Memory) LatestRun(ctx context.Context, origin int64) (campaign.Campaign, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := len(m.campaigns) - 1; i >= 0; i-- {
		if m.campaigns[i].Origin() == origin {
			return m.campaigns[i], true, nil
		}
	}
	return campaign.Campaign{}, false, nil
}

// CampaignRuns (memória).
func (m *Memory) CampaignRuns(ctx context.Context, origin int64, limit int) ([]campaign.Run, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []campaign.Run
	for i := len(m.campaigns) - 1; i >= 0 && len(out) < limit; i-- {
		c := m.campaigns[i]
		if c.Origin() != origin {
			continue
		}
		r := campaign.Run{ID: c.ID, State: c.State, Detail: c.Detail, CreatedBy: c.CreatedBy, CreatedAt: c.CreatedAt, Archived: c.ArchivedAt != nil,
			Machines: len(m.campaignTargets[c.ID])}
		for _, j := range m.jobs {
			if j.campaignID != c.ID {
				continue
			}
			r.Jobs++
			switch j.State {
			case jobs.StateDone:
				r.Done++
			case jobs.StateFailed, jobs.StateRejected, jobs.StateExpired:
				r.Failed++
			}
		}
		out = append(out, r)
	}
	return out, nil
}
