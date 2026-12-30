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

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

const (
	// TalkRetention: por quanto tempo o texto de uma conversa encerrada fica guardado.
	TalkRetention = 30 * 24 * time.Hour
	// TalkIdle: sem mensagem por este tanto, a conversa acabou.
	TalkIdle = 30 * time.Minute
	// TalkNudgeEvery: de quanto em quanto o técnico pode chamar a atenção.
	TalkNudgeEvery = 15 * time.Second
)

// Como uma conversa acabou (Talk.Outcome).
const (
	TalkSolved   = "resolvida" // sem acessar
	TalkToAccess = "acesso"    // seguiu para a Tela remota
	TalkClosed   = "encerrada" // pelo técnico
	TalkByPerson = "pessoa"    // pela pessoa
	TalkIdled    = "parada"    // sem mensagem por TalkIdle
)

// ErrTalkOpen: já há uma conversa aberta neste computador.
var ErrTalkOpen = errors.New("já há uma conversa aberta neste computador")

// Talk é uma conversa com quem está no computador (docs/conversa.md).
type Talk struct {
	ID                   int64
	MachineID, Hostname  string
	OpenedBy             string
	OpenedAt             time.Time
	Target               string // a conta que o técnico escolheu
	Account, DisplayName string // quem recebeu
	SeenAt               *time.Time
	PersonAt             *time.Time
	BusyAt               *time.Time
	LastAt               time.Time
	AccessAt             *time.Time // autorizou uma Tela remota pedida nesta conversa
	ClosedAt             *time.Time
	ClosedBy, Outcome    string
	NoticedAt            *time.Time // a última vez em que a pessoa mexeu na janela, ou escreveu
	Nudges               int
	NudgedAt             *time.Time
	PersonLines          int // quantas mensagens a pessoa escreveu
}

// Open: ainda dá para escrever.
func (t Talk) Open() bool { return t.ClosedAt == nil }

// TalkFilter: MachineID vazio, todos os computadores.
type TalkFilter struct {
	MachineID string
	Open      bool
	Since     time.Time
	Limit     int
}

const talkColumns = `t.id, t.machine_id, coalesce(i.hostname, ''), t.opened_by, t.opened_at, t.target, t.account, t.display_name, t.seen_at, t.person_at, t.busy_at,
	t.last_at, t.access_at, t.closed_at, t.closed_by, t.outcome, t.noticed_at, t.nudges, t.nudged_at,
	(SELECT count(*) FROM talk_lines l WHERE l.talk_id = t.id AND l.who = 'pessoa')`

const talkFrom = ` FROM talks t JOIN machines m ON m.id = t.machine_id LEFT JOIN inventory_reports i ON i.id = m.current_inventory_id `

func scanTalk(row pgx.CollectableRow) (t Talk, err error) {
	err = row.Scan(&t.ID, &t.MachineID, &t.Hostname, &t.OpenedBy, &t.OpenedAt, &t.Target, &t.Account, &t.DisplayName, &t.SeenAt, &t.PersonAt, &t.BusyAt,
		&t.LastAt, &t.AccessAt, &t.ClosedAt, &t.ClosedBy, &t.Outcome, &t.NoticedAt, &t.Nudges, &t.NudgedAt, &t.PersonLines)
	t.OpenedAt, t.LastAt = t.OpenedAt.UTC(), t.LastAt.UTC()
	for _, p := range []**time.Time{&t.SeenAt, &t.PersonAt, &t.BusyAt, &t.AccessAt, &t.ClosedAt, &t.NoticedAt, &t.NudgedAt} {
		if *p != nil {
			u := (*p).UTC()
			*p = &u
		}
	}
	return t, err
}

// OpenTalk abre a conversa com a primeira mensagem do técnico. ErrTalkOpen se já há uma; ok falso: o computador não existe mais, ou foi aposentado.
func (p *Postgres) OpenTalk(ctx context.Context, t Talk, text string) (id int64, ok bool, err error) {
	texto.CleanAll(&t)
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, false, err
	}
	defer tx.Rollback(ctx) // sem efeito depois do Commit
	err = tx.QueryRow(ctx, `
		INSERT INTO talks (machine_id, opened_by, opened_at, target, last_at)
		SELECT id, $2, $3, $4, $3 FROM machines WHERE id = $1 AND retired_at IS NULL
		ON CONFLICT DO NOTHING RETURNING id`, t.MachineID, t.OpenedBy, t.OpenedAt, t.Target).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		var open bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM talks WHERE machine_id = $1 AND closed_at IS NULL)`, t.MachineID).Scan(&open); err != nil {
			return 0, false, err
		}
		if open {
			return 0, false, ErrTalkOpen
		}
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO talk_lines (talk_id, at, who, by_name, body) VALUES ($1, $2, 'ti', $3, $4)`, id, t.OpenedAt, t.OpenedBy, texto.Clean(text)); err != nil {
		return 0, false, err
	}
	return id, true, tx.Commit(ctx)
}

// Talks: da mais nova para a mais antiga.
func (p *Postgres) Talks(ctx context.Context, f TalkFilter) ([]Talk, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+talkColumns+talkFrom+`
		WHERE ($1 = '' OR t.machine_id = $1) AND (NOT $2 OR t.closed_at IS NULL) AND t.opened_at >= $3
		ORDER BY t.id DESC LIMIT $4`, f.MachineID, f.Open, f.Since, limitOr(f.Limit, 1000))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanTalk)
}

// Talk lê uma conversa e as mensagens dela.
func (p *Postgres) Talk(ctx context.Context, id int64) (t Talk, lines []protocol.TalkLine, ok bool, err error) {
	rows, err := p.pool.Query(ctx, `SELECT `+talkColumns+talkFrom+`WHERE t.id = $1`, id)
	if err != nil {
		return t, nil, false, err
	}
	t, err = pgx.CollectExactlyOneRow(rows, scanTalk)
	if errors.Is(err, pgx.ErrNoRows) {
		return t, nil, false, nil
	}
	if err != nil {
		return t, nil, false, err
	}
	rows, err = p.pool.Query(ctx, `SELECT id, at, who, by_name, body FROM talk_lines WHERE talk_id = $1 ORDER BY id`, id)
	if err != nil {
		return t, nil, false, err
	}
	lines, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (l protocol.TalkLine, err error) {
		err = row.Scan(&l.ID, &l.At, &l.From, &l.By, &l.Text)
		l.At = l.At.UTC()
		return l, err
	})
	return t, lines, err == nil, err
}

// SayTalk acrescenta uma mensagem. ok falso: a conversa acabou, ou já tem protocol.MaxTalkLines.
func (p *Postgres) SayTalk(ctx context.Context, id int64, l protocol.TalkLine) (ok bool, err error) {
	texto.CleanAll(&l)
	tag, err := p.pool.Exec(ctx, `
		WITH t AS (UPDATE talks SET last_at = $2 WHERE id = $1 AND closed_at IS NULL
			AND (SELECT count(*) FROM talk_lines WHERE talk_id = $1) < $6 RETURNING id)
		INSERT INTO talk_lines (talk_id, at, who, by_name, body) SELECT id, $2, $3, $4, $5 FROM t`, id, l.At, l.From, l.By, l.Text, protocol.MaxTalkLines)
	return tag.RowsAffected() == 1, err
}

// MeetTalk anota que a conta está com a conversa: a primeira fica com ela. shown: a página está aberta; busy: há uma apresentação em tela cheia. ok falso:
// a conversa não é deste computador ou é de outra conta. Vale também para a encerrada, sem mudar nada, para quem participou ver o fim.
func (p *Postgres) MeetTalk(ctx context.Context, id int64, machineID, account, name string, shown, busy bool, now time.Time) (ok bool, err error) {
	texto.CleanAll(&account)
	texto.CleanAll(&name)
	tag, err := p.pool.Exec(ctx, `
		UPDATE talks SET account = CASE WHEN closed_at IS NULL THEN $3 ELSE account END, display_name = CASE WHEN closed_at IS NULL AND $4 <> '' THEN $4 ELSE display_name END,
			seen_at = CASE WHEN $5 AND closed_at IS NULL THEN coalesce(seen_at, $7) ELSE seen_at END,
			person_at = CASE WHEN $5 AND closed_at IS NULL THEN $7 ELSE person_at END,
			busy_at = CASE WHEN closed_at IS NOT NULL THEN busy_at WHEN $6 THEN $7 WHEN $5 THEN NULL ELSE busy_at END
		WHERE id = $1 AND machine_id = $2 AND (lower(account) = lower($3) OR account = '' AND closed_at IS NULL AND (target = '' OR lower(target) = lower($3)))`,
		id, machineID, account, name, shown, busy, now)
	return tag.RowsAffected() == 1, err
}

// NoticeTalk anota que a pessoa percebeu a conversa.
func (p *Postgres) NoticeTalk(ctx context.Context, id int64, now time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE talks SET noticed_at = $2 WHERE id = $1 AND closed_at IS NULL`, id, now)
	return err
}

// NudgeTalk pede à Central que chame a atenção da pessoa. ok falso: a conversa acabou, ou a última vez foi há menos de TalkNudgeEvery.
func (p *Postgres) NudgeTalk(ctx context.Context, id int64, now time.Time) (ok bool, err error) {
	tag, err := p.pool.Exec(ctx, `UPDATE talks SET nudges = nudges + 1, nudged_at = $2 WHERE id = $1 AND closed_at IS NULL AND (nudged_at IS NULL OR nudged_at <= $3)`,
		id, now, now.Add(-TalkNudgeEvery))
	return tag.RowsAffected() == 1, err
}

// closeAs: como termina a conversa em que houve acesso.
const closeAs = `CASE WHEN access_at IS NOT NULL THEN 'acesso' ELSE `

// CloseTalk encerra; a em que houve acesso termina como TalkToAccess. closed falso: já estava encerrada.
func (p *Postgres) CloseTalk(ctx context.Context, id int64, by, outcome string, now time.Time) (closed bool, err error) {
	texto.CleanAll(&by)
	tag, err := p.pool.Exec(ctx, `UPDATE talks SET closed_at = $2, closed_by = $3, outcome = `+closeAs+`$4 END WHERE id = $1 AND closed_at IS NULL`, id, now, by, outcome)
	return tag.RowsAffected() == 1, err
}

// CloseIdleTalks encerra as que estão sem mensagem há TalkIdle.
func (p *Postgres) CloseIdleTalks(ctx context.Context, now time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE talks SET closed_at = $1, outcome = `+closeAs+`'parada' END WHERE closed_at IS NULL AND last_at < $2`, now, now.Add(-TalkIdle))
	return err
}

// TalkAccessed anota que a pessoa autorizou a Tela remota pedida na conversa. Vale também para a que já se encerrou.
func (p *Postgres) TalkAccessed(ctx context.Context, id int64, now time.Time) error {
	_, err := p.pool.Exec(ctx, `UPDATE talks SET access_at = coalesce(access_at, $2), outcome = CASE WHEN closed_at IS NULL THEN '' ELSE 'acesso' END WHERE id = $1`, id, now)
	return err
}

// TalkCounts: as conversas de um período.
type TalkCounts struct {
	Total    int
	Solved   int // sem acessar
	Accessed int
	Silent   int // encerradas sem a pessoa responder
}

// CountTalks conta as abertas desde since.
func (p *Postgres) CountTalks(ctx context.Context, since time.Time) (c TalkCounts, err error) {
	err = p.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE outcome = 'resolvida'), count(*) FILTER (WHERE access_at IS NOT NULL),
		count(*) FILTER (WHERE closed_at IS NOT NULL AND outcome <> 'resolvida' AND access_at IS NULL AND NOT EXISTS (SELECT 1 FROM talk_lines l WHERE l.talk_id = t.id AND l.who = 'pessoa'))
		FROM talks t WHERE opened_at >= $1`, since).Scan(&c.Total, &c.Solved, &c.Accessed, &c.Silent)
	return c, err
}

// mergeTalks: na mescla, as conversas seguem com o equipamento; a aberta no registro que sai acaba.
func mergeTalks(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string, at time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE talks SET machine_id = $2, outcome = CASE WHEN closed_at IS NULL THEN `+closeAs+`'parada' END ELSE outcome END, closed_at = coalesce(closed_at, $3)
		WHERE machine_id = $1`, source, target, at)
	return err
}

// --- Memória --------------------------------------------------------------------------------

type memTalk struct {
	Talk
	lines []protocol.TalkLine
}

func (m *Memory) talk(id int64) *memTalk {
	if i := slices.IndexFunc(m.talks, func(t *memTalk) bool { return t.ID == id }); i >= 0 {
		return m.talks[i]
	}
	return nil
}

// viewTalk: a cópia com o que vem de outras tabelas.
func (m *Memory) viewTalk(t *memTalk) Talk {
	v := t.Talk
	if mm := m.machines[t.MachineID]; mm != nil && mm.inventory != nil {
		v.Hostname = mm.inventory.OS.Hostname
	}
	for _, l := range t.lines {
		if l.From == protocol.TalkPerson {
			v.PersonLines++
		}
	}
	return v
}

func (m *Memory) OpenTalk(_ context.Context, t Talk, text string) (int64, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&t)
	if slices.ContainsFunc(m.talks, func(o *memTalk) bool { return o.MachineID == t.MachineID && o.Open() }) {
		return 0, false, ErrTalkOpen
	}
	if mm := m.machines[t.MachineID]; mm == nil || !mm.retiredAt.IsZero() {
		return 0, false, nil
	}
	m.talkSeq++
	m.lineSeq++
	n := &memTalk{Talk: Talk{ID: m.talkSeq, MachineID: t.MachineID, OpenedBy: t.OpenedBy, OpenedAt: t.OpenedAt, Target: t.Target, LastAt: t.OpenedAt}}
	n.lines = []protocol.TalkLine{{ID: m.lineSeq, At: t.OpenedAt, From: protocol.TalkIT, By: t.OpenedBy, Text: texto.Clean(text)}}
	m.talks = append(m.talks, n)
	return n.ID, true, nil
}

func (m *Memory) Talks(_ context.Context, f TalkFilter) ([]Talk, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []Talk{}
	for _, t := range m.talks {
		if m.machines[t.MachineID] != nil && (f.MachineID == "" || t.MachineID == f.MachineID) && (!f.Open || t.Open()) && !t.OpenedAt.Before(f.Since) {
			out = append(out, m.viewTalk(t))
		}
	}
	slices.SortFunc(out, func(x, y Talk) int { return cmp.Compare(y.ID, x.ID) })
	return out[:min(len(out), limitOr(f.Limit, 1000))], nil
}

func (m *Memory) Talk(_ context.Context, id int64) (Talk, []protocol.TalkLine, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t := m.talk(id)
	if t == nil || m.machines[t.MachineID] == nil {
		return Talk{}, nil, false, nil
	}
	return m.viewTalk(t), slices.Clone(t.lines), true, nil
}

func (m *Memory) SayTalk(_ context.Context, id int64, l protocol.TalkLine) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.talk(id)
	if t == nil || !t.Open() || len(t.lines) >= protocol.MaxTalkLines {
		return false, nil
	}
	texto.CleanAll(&l)
	m.lineSeq++
	l.ID, t.LastAt = m.lineSeq, l.At
	t.lines = append(t.lines, l)
	return true, nil
}

func (m *Memory) MeetTalk(_ context.Context, id int64, machineID, account, name string, shown, busy bool, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.talk(id)
	if t == nil || t.MachineID != machineID {
		return false, nil
	}
	mine := strings.EqualFold(t.Account, account)
	if !mine && (t.Account != "" || !t.Open() || t.Target != "" && !strings.EqualFold(t.Target, account)) {
		return false, nil
	}
	if !t.Open() {
		return true, nil
	}
	t.Account = account
	if name != "" {
		t.DisplayName = name
	}
	if shown {
		if t.PersonAt, t.BusyAt = &now, nil; t.SeenAt == nil {
			t.SeenAt = &now
		}
	}
	if busy {
		t.BusyAt = &now
	}
	return true, nil
}

func (m *Memory) NoticeTalk(_ context.Context, id int64, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.talk(id); t != nil && t.Open() {
		t.NoticedAt = &now
	}
	return nil
}

func (m *Memory) NudgeTalk(_ context.Context, id int64, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.talk(id)
	if t == nil || !t.Open() || t.NudgedAt != nil && t.NudgedAt.After(now.Add(-TalkNudgeEvery)) {
		return false, nil
	}
	t.Nudges, t.NudgedAt = t.Nudges+1, &now
	return true, nil
}

func (m *Memory) CloseTalk(_ context.Context, id int64, by, outcome string, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t := m.talk(id)
	if t == nil || !t.Open() {
		return false, nil
	}
	t.close(by, outcome, now)
	return true, nil
}

func (t *memTalk) close(by, outcome string, now time.Time) {
	if t.AccessAt != nil {
		outcome = TalkToAccess
	}
	t.ClosedAt, t.ClosedBy, t.Outcome = &now, by, outcome
}

func (m *Memory) TalkAccessed(_ context.Context, id int64, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if t := m.talk(id); t != nil {
		if t.AccessAt == nil {
			t.AccessAt = &now
		}
		if !t.Open() {
			t.Outcome = TalkToAccess
		}
	}
	return nil
}

func (m *Memory) CountTalks(_ context.Context, since time.Time) (c TalkCounts, err error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, t := range m.talks {
		if t.OpenedAt.Before(since) {
			continue
		}
		switch c.Total++; {
		case t.Outcome == TalkSolved:
			c.Solved++
		case t.AccessAt != nil:
			c.Accessed++
		case !t.Open() && m.viewTalk(t).PersonLines == 0:
			c.Silent++
		}
	}
	return c, nil
}

func (m *Memory) CloseIdleTalks(_ context.Context, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.talks {
		if t.Open() && t.LastAt.Before(now.Add(-TalkIdle)) {
			t.close("", TalkIdled, now)
		}
	}
	return nil
}

func (m *Memory) mergeTalks(source, target string, at time.Time) {
	for _, t := range m.talks {
		if t.MachineID != source {
			continue
		}
		if t.MachineID = target; t.Open() {
			t.close("", TalkIdled, at)
		}
	}
}
