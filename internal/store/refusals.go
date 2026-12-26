package store

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/texto"
)

// Os computadores que tentaram se registrar e não puderam (migração 0142, docs/registros-recusados.md).

const (
	// maxRefused: os guardados com um token que o servidor conhece. Os outros têm teto à parte: qualquer um na rede inventa um token, e a
	// lista dele não pode empurrar para fora quem está mesmo esperando.
	maxRefused        = 2000
	maxRefusedUnknown = 200
	// RefusedRetention: quem parou de tentar há mais que isso sai da lista.
	RefusedRetention = 30 * 24 * time.Hour
)

// tidyRefused deixa numa linha e num tamanho razoável o que o computador disse de si.
func tidyRefused(r identity.RefusedEnrollment) identity.RefusedEnrollment {
	line := func(s string, n int) string { return texto.Clip(strings.Join(strings.Fields(texto.Clean(s)), " "), n) }
	r.Computer, r.Hostname, r.OSFamily = line(r.Computer, 200), line(r.Hostname, 100), line(r.OSFamily, 20)
	r.AgentVersion, r.Address = line(r.AgentVersion, 40), line(r.Address, 64)
	return r
}

// NoteRefusedEnrollment guarda quem tentou se registrar e não pôde. O mesmo computador ocupa uma linha só, com a última recusa.
func (p *Postgres) NoteRefusedEnrollment(ctx context.Context, r identity.RefusedEnrollment) error {
	r = tidyRefused(r)
	if r.Computer == "" {
		return nil
	}
	var token *int64
	if r.TokenID != 0 {
		token = &r.TokenID
	}
	var fresh bool
	err := p.pool.QueryRow(ctx, `
		INSERT INTO enrollment_refusals AS e (computer, token_id, reason, hostname, os_family, agent_version, address, via_relay, first_at, last_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $9)
		ON CONFLICT (computer) DO UPDATE SET token_id = excluded.token_id, reason = excluded.reason, hostname = excluded.hostname,
			os_family = excluded.os_family, agent_version = excluded.agent_version, address = excluded.address, via_relay = excluded.via_relay,
			tries = e.tries + 1, last_at = greatest(e.last_at, excluded.last_at)
		RETURNING xmax = 0`,
		r.Computer, token, r.Reason, r.Hostname, r.OSFamily, r.AgentVersion, r.Address, r.ViaRelay, r.LastAt).Scan(&fresh)
	if err != nil || !fresh {
		return err
	}
	keep := maxRefused
	if token == nil {
		keep = maxRefusedUnknown
	}
	_, err = p.pool.Exec(ctx, `
		DELETE FROM enrollment_refusals WHERE id IN (
			SELECT id FROM enrollment_refusals WHERE (token_id IS NULL) = $1 ORDER BY last_at DESC, id DESC OFFSET $2)`, token == nil, keep)
	return err
}

// RefusedEnrollments lista quem não conseguiu se registrar, do que tentou por último para trás.
func (p *Postgres) RefusedEnrollments(ctx context.Context) ([]identity.RefusedEnrollment, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, computer, coalesce(token_id, 0), reason, hostname, os_family, agent_version, address, via_relay, tries, first_at, last_at
		FROM enrollment_refusals ORDER BY last_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []identity.RefusedEnrollment{}
	for rows.Next() {
		var r identity.RefusedEnrollment
		if err := rows.Scan(&r.ID, &r.Computer, &r.TokenID, &r.Reason, &r.Hostname, &r.OSFamily, &r.AgentVersion, &r.Address, &r.ViaRelay, &r.Tries,
			&r.FirstAt, &r.LastAt); err != nil {
			return nil, err
		}
		r.FirstAt, r.LastAt = r.FirstAt.UTC(), r.LastAt.UTC()
		list = append(list, r)
	}
	return list, rows.Err()
}

// ClearRefusedEnrollments esvazia a lista. Quem ainda tenta volta para ela na próxima tentativa.
func (p *Postgres) ClearRefusedEnrollments(ctx context.Context) (int64, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM enrollment_refusals`)
	return tag.RowsAffected(), err
}

// RenewEnrollmentToken dá prazo e usos novos a um token, que continua com o mesmo valor: o instalador que já está na rede volta a servir.
// more é quantos computadores ainda entram com ele a partir de agora; 0: sem limite. O revogado não volta. Devolve false se não achou o que renovar.
func (p *Postgres) RenewEnrollmentToken(ctx context.Context, id int64, expiresAt time.Time, more int) (bool, error) {
	tag, err := p.pool.Exec(ctx, `
		UPDATE enrollment_tokens SET expires_at = $2, renewed_at = now(), max_uses = CASE WHEN $3::int = 0 THEN 0 ELSE uses + $3::int END
		WHERE id = $1 AND revoked_at IS NULL`, id, expiresAt, more)
	return tag.RowsAffected() == 1, err
}

// NoteRefusedEnrollment, na memória.
func (m *Memory) NoteRefusedEnrollment(_ context.Context, r identity.RefusedEnrollment) error {
	r = tidyRefused(r)
	if r.Computer == "" {
		return nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, old := range m.refused {
		if old.Computer == r.Computer {
			r.ID, r.FirstAt, r.Tries = old.ID, old.FirstAt, old.Tries+1
			if old.LastAt.After(r.LastAt) {
				r.LastAt = old.LastAt
			}
			m.refused[i] = r
			return nil
		}
	}
	m.refusedSeq++
	r.ID, r.FirstAt, r.Tries = m.refusedSeq, r.LastAt, 1
	m.refused = append(m.refused, r)
	keep, n := maxRefused, 0
	if r.TokenID == 0 {
		keep = maxRefusedUnknown
	}
	slices.SortStableFunc(m.refused, newestRefused)
	m.refused = slices.DeleteFunc(m.refused, func(x identity.RefusedEnrollment) bool {
		if (x.TokenID == 0) != (r.TokenID == 0) {
			return false
		}
		n++
		return n > keep
	})
	return nil
}

func newestRefused(a, b identity.RefusedEnrollment) int {
	if c := b.LastAt.Compare(a.LastAt); c != 0 {
		return c
	}
	return int(b.ID - a.ID)
}

// RefusedEnrollments, na memória.
func (m *Memory) RefusedEnrollments(context.Context) ([]identity.RefusedEnrollment, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := append([]identity.RefusedEnrollment{}, m.refused...)
	slices.SortFunc(list, newestRefused)
	return list, nil
}

// ClearRefusedEnrollments, na memória.
func (m *Memory) ClearRefusedEnrollments(context.Context) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := int64(len(m.refused))
	m.refused = nil
	return n, nil
}

// enrolled tira da lista o computador que entrou. Quem chama já tem a trava.
func (m *Memory) enrolled(nm identity.NewMachine) {
	m.refused = slices.DeleteFunc(m.refused, func(r identity.RefusedEnrollment) bool { return sameRefused(r, nm) })
}

// sameRefused: o computador recusado é o que acabou de entrar. O nome também vale: a placa-mãe trocada muda o resto.
func sameRefused(r identity.RefusedEnrollment, nm identity.NewMachine) bool {
	return slices.Contains(refusedKeys(nm.Keys), r.Computer) || r.Hostname != "" && strings.EqualFold(r.Hostname, refusedName(nm))
}

// refusedKeys: as chaves com que o computador pode ter ficado na lista.
func refusedKeys(k identity.Keys) []string {
	return []string{k.Computer(), identity.Keys{InstallID: k.InstallID}.Computer()}
}

func refusedName(nm identity.NewMachine) string {
	return tidyRefused(identity.RefusedEnrollment{Hostname: nm.Evidence.Hostname}).Hostname
}

// RenewEnrollmentToken, na memória.
func (m *Memory) RenewEnrollmentToken(_ context.Context, id int64, expiresAt time.Time, more int) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, t := range m.tokens {
		if t.ID == id && t.RevokedAt == nil {
			now := m.now()
			t.ExpiresAt, t.RenewedAt, t.MaxUses = expiresAt, &now, 0
			if more > 0 {
				t.MaxUses = t.Uses + more
			}
			return true, nil
		}
	}
	return false, nil
}
