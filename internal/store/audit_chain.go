package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// A trilha de auditoria encadeada (migração 0097): cada evento leva o hash do anterior. O
// PostgreSQL calcula no gatilho (audit_event_hash); AuditHash é a mesma conta em Go (a memória
// e os testes; o teste com PostgreSQL confere que as duas batem).

// AuditHash: o hash de um evento, dado o hash do anterior.
func AuditHash(prev string, e AuditEvent) string {
	h := sha256.New()
	for _, v := range []string{prev, strconv.FormatInt(e.ID, 10), e.At.UTC().Truncate(time.Microsecond).Format("2006-01-02T15:04:05.000000"),
		e.Username, e.Source, e.Action, e.Target, e.Detail, e.Remote, e.RequestID} {
		fmt.Fprintf(h, "%d:%s", len(v), v)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// AuditChain é o resultado da conferência da trilha.
type AuditChain struct {
	Chained  int64  // eventos encadeados conferidos
	Legacy   int64  // eventos de antes do encadeamento (sem hash)
	FirstID  int64  // o primeiro evento encadeado que restou (a retenção apaga os mais antigos)
	LastID   int64  // o último evento encadeado: a âncora
	LastHash string // o hash dele
	// BrokenID: o primeiro evento em que a corrente não fecha (0: íntegra), e por quê.
	BrokenID int64
	Problem  string
	Kind     string // apagado, alterado ou sem-hash
}

// OK: a corrente fecha do primeiro ao último evento que restou.
func (c AuditChain) OK() bool { return c.BrokenID == 0 }

// chainRow: o que a conferência lê de cada evento.
type chainRow struct {
	id             int64
	prev, hash, ok string // ok: o hash recalculado
}

// checkChain confere a sequência, na ordem dos ids.
func checkChain(next func() (chainRow, bool, error)) (AuditChain, error) {
	var c AuditChain
	last := ""
	for {
		r, more, err := next()
		if err != nil || !more {
			return c, err
		}
		if r.hash == "" {
			if c.Chained > 0 && c.BrokenID == 0 {
				c.BrokenID, c.Problem, c.Kind = r.id, "evento sem hash depois do encadeamento (gravado com o gatilho desligado?)", "sem-hash"
			}
			if c.Chained == 0 {
				c.Legacy++
			}
			continue
		}
		if c.Chained == 0 {
			c.FirstID = r.id // o anterior dele pode ter saído pela retenção
		} else if r.prev != last && c.BrokenID == 0 {
			c.BrokenID, c.Problem, c.Kind = r.id, "o hash do anterior não bate: um evento antes deste foi apagado ou alterado", "apagado"
		}
		if r.ok != r.hash && c.BrokenID == 0 {
			c.BrokenID, c.Problem, c.Kind = r.id, "o conteúdo não bate com o hash: o evento foi alterado", "alterado"
		}
		c.Chained++
		c.LastID, c.LastHash, last = r.id, r.hash, r.hash
	}
}

// VerifyAuditChain confere a trilha inteira no banco (o hash recalculado pelo próprio banco).
func (p *Postgres) VerifyAuditChain(ctx context.Context) (AuditChain, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, prev_hash, hash,
		CASE WHEN hash = '' THEN '' ELSE audit_event_hash(prev_hash, id, at, username, source, action, target, detail, remote, request_id) END
		FROM audit_events ORDER BY id`)
	if err != nil {
		return AuditChain{}, err
	}
	defer rows.Close()
	c, err := checkChain(func() (chainRow, bool, error) {
		if !rows.Next() {
			return chainRow{}, false, rows.Err()
		}
		var r chainRow
		err := rows.Scan(&r.id, &r.prev, &r.hash, &r.ok)
		return r, err == nil, err
	})
	return c, err
}

// AuditAnchor: o último evento encadeado (id e hash), para a âncora no log do servidor.
func (p *Postgres) AuditAnchor(ctx context.Context) (int64, string, error) {
	var id int64
	var hash string
	err := p.pool.QueryRow(ctx, `SELECT id, hash FROM audit_events WHERE hash <> '' ORDER BY id DESC LIMIT 1`).Scan(&id, &hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", nil
	}
	return id, hash, err
}

// VerifyAuditChain na memória.
func (m *Memory) VerifyAuditChain(ctx context.Context) (AuditChain, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	i := 0
	return checkChain(func() (chainRow, bool, error) {
		if i >= len(m.audit) {
			return chainRow{}, false, nil
		}
		e := m.audit[i]
		i++
		r := chainRow{id: e.ID, prev: e.PrevHash, hash: e.Hash}
		if e.Hash != "" {
			r.ok = AuditHash(e.PrevHash, e)
		}
		return r, true, nil
	})
}

// AuditAnchor na memória.
func (m *Memory) AuditAnchor(ctx context.Context) (int64, string, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for i := len(m.audit) - 1; i >= 0; i-- {
		if m.audit[i].Hash != "" {
			return m.audit[i].ID, m.audit[i].Hash, nil
		}
	}
	return 0, "", nil
}
