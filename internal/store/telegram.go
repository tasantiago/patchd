package store

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// O vínculo das contas do painel com o Telegram (docs/telegram.md, migração 0099).

// TelegramLink: uma conta do painel e o Telegram dela.
type TelegramLink struct {
	Source, Username string
	TelegramID       int64 // 0: ainda sem vínculo (só o PIN, ou um código esperando)
	TelegramName     string
	HasTOTP          bool
	TOTPSecret       []byte // o segredo do autenticador, selado (internal/machinebox): nunca vai para a tela
	TOTPStep         int64  // o último passo de 30 s aceito
	TOTPAt           *time.Time
	CodeExpires      *time.Time
	Failures         int
	LockedUntil      *time.Time
	LinkedAt         *time.Time
	Role             string // o perfil no último login da conta (na local, vale o do cadastro)
	// A conta desativada no AD (docs/contas-desativadas.md): panel.AccountState, ou vazio. ADSeen: já foi achada lá.
	Blocked   string
	BlockedAt *time.Time
	ADSeen    bool
}

// ErrTelegramCode: código desconhecido, vencido ou já usado.
var ErrTelegramCode = errors.New("código de vínculo inválido ou vencido")

// ErrTelegramTaken: o Telegram já está vinculado a outra conta.
var ErrTelegramTaken = errors.New("este Telegram já está vinculado a outra conta do painel")

const tgCols = `source, username, coalesce(telegram_id, 0), telegram_name, totp_secret, totp_step, totp_at, code_expires, failures, locked_until, linked_at, role, blocked, blocked_at, ad_seen`

func scanTelegram(r pgx.Row) (TelegramLink, error) {
	var l TelegramLink
	err := r.Scan(&l.Source, &l.Username, &l.TelegramID, &l.TelegramName, &l.TOTPSecret, &l.TOTPStep, &l.TOTPAt, &l.CodeExpires, &l.Failures,
		&l.LockedUntil, &l.LinkedAt, &l.Role, &l.Blocked, &l.BlockedAt, &l.ADSeen)
	l.HasTOTP = len(l.TOTPSecret) > 0
	l.CodeExpires, l.LockedUntil, l.LinkedAt, l.TOTPAt = utc(l.CodeExpires), utc(l.LockedUntil), utc(l.LinkedAt), utc(l.TOTPAt)
	l.BlockedAt = utc(l.BlockedAt)
	return l, err
}

// TelegramLinks: todas as contas com linha (vinculadas, com PIN ou com código esperando).
func (p *Postgres) TelegramLinks(ctx context.Context) ([]TelegramLink, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+tgCols+` FROM telegram_links ORDER BY username, source`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (TelegramLink, error) { return scanTelegram(r) })
}

// TelegramLinkByID: a conta vinculada ao Telegram id.
func (p *Postgres) TelegramLinkByID(ctx context.Context, id int64) (TelegramLink, bool, error) {
	l, err := scanTelegram(p.pool.QueryRow(ctx, `SELECT `+tgCols+` FROM telegram_links WHERE telegram_id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return TelegramLink{}, false, nil
	}
	return l, err == nil, err
}

// SetTelegramTOTP grava o segredo selado do autenticador da conta (cria a linha se preciso),
// com o passo do código que confirmou o cadastro (já usado), e zera as tentativas e a trava.
func (p *Postgres) SetTelegramTOTP(ctx context.Context, source, username string, sealed []byte, step int64, now time.Time) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO telegram_links (source, username, totp_secret, totp_step, totp_at, updated_at) VALUES ($1, $2, $3, $4, $5, $5)
		ON CONFLICT (source, username) DO UPDATE SET totp_secret = $3, totp_step = $4, totp_at = $5, failures = 0, locked_until = NULL, updated_at = $5`,
		source, username, sealed, step, now)
	return err
}

// SetTelegramRole anota o perfil da conta, se ela tem linha (o login no painel e o cadastro chamam). Quem acabou de entrar
// está ativo: o bloqueio sai, e a próxima conferência do AD parte do zero.
func (p *Postgres) SetTelegramRole(ctx context.Context, source, username, role string) error {
	_, err := p.pool.Exec(ctx, `UPDATE telegram_links SET role = $3, ad_seen = ad_seen AND blocked = '', blocked = '', blocked_at = NULL
		WHERE source = $1 AND username = $2 AND (role <> $3 OR blocked <> '')`, source, username, role)
	return err
}

// SetTelegramBlocked grava o que o AD disse da conta: o motivo do bloqueio, ou vazio (ativa). Devolve se o bloqueio mudou.
func (p *Postgres) SetTelegramBlocked(ctx context.Context, source, username, reason string, at time.Time) (bool, error) {
	var changed bool
	err := p.pool.QueryRow(ctx, `UPDATE telegram_links l SET blocked = $3, ad_seen = true,
		blocked_at = CASE WHEN $3 = '' THEN NULL WHEN o.blocked = '' THEN $4 ELSE o.blocked_at END
		FROM (SELECT source, username, blocked, blocked_at FROM telegram_links WHERE source = $1 AND username = $2 FOR UPDATE) o
		WHERE l.source = o.source AND l.username = o.username RETURNING o.blocked <> $3`, source, username, reason, at).Scan(&changed)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return changed, err
}

// NewTelegramCode guarda o hash do código de vínculo da conta, válido até expires (um código
// por conta: o novo substitui o anterior).
func (p *Postgres) NewTelegramCode(ctx context.Context, source, username, codeHash string, expires, now time.Time) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO telegram_links (source, username, code_hash, code_expires, updated_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (source, username) DO UPDATE SET code_hash = $3, code_expires = $4, updated_at = $5`,
		source, username, codeHash, expires, now)
	return err
}

// ConsumeTelegramCode usa o código (uma vez): liga o Telegram id à conta dona do código.
func (p *Postgres) ConsumeTelegramCode(ctx context.Context, codeHash string, id int64, name string, now time.Time) (TelegramLink, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return TelegramLink{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var source, username string
	err = tx.QueryRow(ctx, `SELECT source, username FROM telegram_links WHERE code_hash = $1 AND code_expires > $2 FOR UPDATE`, codeHash, now).
		Scan(&source, &username)
	if errors.Is(err, pgx.ErrNoRows) {
		return TelegramLink{}, ErrTelegramCode
	}
	if err != nil {
		return TelegramLink{}, err
	}
	var other int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM telegram_links WHERE telegram_id = $1 AND NOT (source = $2 AND username = $3)`, id, source, username).
		Scan(&other); err != nil {
		return TelegramLink{}, err
	}
	if other > 0 {
		return TelegramLink{}, ErrTelegramTaken
	}
	l, err := scanTelegram(tx.QueryRow(ctx, `UPDATE telegram_links SET telegram_id = $3, telegram_name = $4, code_hash = NULL, code_expires = NULL,
		failures = 0, locked_until = NULL, linked_at = $5, updated_at = $5 WHERE source = $1 AND username = $2 RETURNING `+tgCols,
		source, username, id, clipRunes(name, 100), now))
	if err != nil {
		return TelegramLink{}, err
	}
	return l, tx.Commit(ctx)
}

// TelegramAuthFailed conta uma tentativa errada; na max-ésima seguida, trava o vínculo até
// lockUntil (e zera a conta). Devolve se travou.
func (p *Postgres) TelegramAuthFailed(ctx context.Context, id int64, maxFailures int, lockUntil, now time.Time) (bool, error) {
	var locked bool
	err := p.pool.QueryRow(ctx, `UPDATE telegram_links SET
		failures = CASE WHEN failures + 1 >= $2 THEN 0 ELSE failures + 1 END,
		locked_until = CASE WHEN failures + 1 >= $2 THEN $3 ELSE locked_until END, updated_at = $4
		WHERE telegram_id = $1 RETURNING locked_until IS NOT NULL AND locked_until > $4`, id, maxFailures, lockUntil, now).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return locked, err
}

// TelegramTOTPOK aceita o código do passo step: só se for depois do último aceito (o mesmo
// código, ou um anterior, não vale de novo, nem em dois servidores ao mesmo tempo). Zera as
// tentativas erradas. false: passo já usado.
func (p *Postgres) TelegramTOTPOK(ctx context.Context, id, step int64, now time.Time) (bool, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE telegram_links SET totp_step = $2, failures = 0, updated_at = $3
		WHERE telegram_id = $1 AND totp_step < $2`, id, step, now)
	return tag.RowsAffected() > 0, err
}

// DeleteTelegramLink apaga a linha da conta (o vínculo, o autenticador e o código).
func (p *Postgres) DeleteTelegramLink(ctx context.Context, source, username string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM telegram_links WHERE source = $1 AND username = $2`, source, username)
	return tag.RowsAffected() > 0, err
}

func clipRunes(s string, n int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) > n {
		r = r[:n]
	}
	return string(r)
}

// --- Memória ---------------------------------------------------------------------------

type memTelegram struct {
	TelegramLink
	codeHash string
}

func tgKey(source, username string) string { return source + "\x00" + username }

func (m *Memory) tg() map[string]*memTelegram {
	if m.tgLinks == nil {
		m.tgLinks = map[string]*memTelegram{}
	}
	return m.tgLinks
}

func (m *Memory) TelegramLinks(ctx context.Context) ([]TelegramLink, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	var out []TelegramLink
	for _, l := range m.tgLinks {
		out = append(out, l.TelegramLink)
	}
	slices.SortFunc(out, func(a, b TelegramLink) int {
		if c := strings.Compare(a.Username, b.Username); c != 0 {
			return c
		}
		return strings.Compare(a.Source, b.Source)
	})
	return out, nil
}

func (m *Memory) TelegramLinkByID(ctx context.Context, id int64) (TelegramLink, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, l := range m.tgLinks {
		if id != 0 && l.TelegramID == id {
			return l.TelegramLink, true, nil
		}
	}
	return TelegramLink{}, false, nil
}

func (m *Memory) entry(source, username string) *memTelegram {
	k := tgKey(source, username)
	l := m.tg()[k]
	if l == nil {
		l = &memTelegram{TelegramLink: TelegramLink{Source: source, Username: username, Role: "admin"}}
		m.tg()[k] = l
	}
	return l
}

func (m *Memory) SetTelegramTOTP(ctx context.Context, source, username string, sealed []byte, step int64, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.entry(source, username)
	at := now.UTC()
	l.TOTPSecret, l.HasTOTP, l.TOTPStep, l.TOTPAt = append([]byte(nil), sealed...), len(sealed) > 0, step, &at
	l.Failures, l.LockedUntil = 0, nil
	return nil
}

func (m *Memory) SetTelegramRole(_ context.Context, source, username, role string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if l := m.tgLinks[tgKey(source, username)]; l != nil {
		l.Role, l.ADSeen = role, l.ADSeen && l.Blocked == ""
		l.Blocked, l.BlockedAt = "", nil
	}
	return nil
}

func (m *Memory) SetTelegramBlocked(_ context.Context, source, username, reason string, at time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	l := m.tgLinks[tgKey(source, username)]
	if l == nil {
		return false, nil
	}
	changed := l.Blocked != reason
	switch at := at.UTC(); {
	case reason == "":
		l.BlockedAt = nil
	case l.Blocked == "":
		l.BlockedAt = &at
	}
	l.Blocked, l.ADSeen = reason, true
	return changed, nil
}

func (m *Memory) NewTelegramCode(ctx context.Context, source, username, codeHash string, expires, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.tgLinks {
		if o.codeHash == codeHash && (o.Source != source || o.Username != username) {
			return errors.New("código repetido")
		}
	}
	l := m.entry(source, username)
	e := expires.UTC()
	l.codeHash, l.CodeExpires = codeHash, &e
	return nil
}

func (m *Memory) ConsumeTelegramCode(ctx context.Context, codeHash string, id int64, name string, now time.Time) (TelegramLink, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var l *memTelegram
	for _, o := range m.tgLinks {
		if codeHash != "" && o.codeHash == codeHash && o.CodeExpires != nil && o.CodeExpires.After(now) {
			l = o
		}
	}
	if l == nil {
		return TelegramLink{}, ErrTelegramCode
	}
	for _, o := range m.tgLinks {
		if o != l && o.TelegramID == id {
			return TelegramLink{}, ErrTelegramTaken
		}
	}
	at := now.UTC()
	l.TelegramID, l.TelegramName, l.codeHash, l.CodeExpires = id, clipRunes(name, 100), "", nil
	l.Failures, l.LockedUntil, l.LinkedAt = 0, nil, &at
	return l.TelegramLink, nil
}

func (m *Memory) TelegramAuthFailed(ctx context.Context, id int64, maxFailures int, lockUntil, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.tgLinks {
		if id != 0 && l.TelegramID == id {
			l.Failures++
			if l.Failures >= maxFailures {
				u := lockUntil.UTC()
				l.Failures, l.LockedUntil = 0, &u
			}
			return l.LockedUntil != nil && l.LockedUntil.After(now), nil
		}
	}
	return false, nil
}

func (m *Memory) TelegramTOTPOK(ctx context.Context, id, step int64, now time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, l := range m.tgLinks {
		if id != 0 && l.TelegramID == id && l.TOTPStep < step {
			l.TOTPStep, l.Failures = step, 0
			return true, nil
		}
	}
	return false, nil
}

func (m *Memory) DeleteTelegramLink(ctx context.Context, source, username string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := tgKey(source, username)
	_, ok := m.tgLinks[k]
	delete(m.tgLinks, k)
	return ok, nil
}
