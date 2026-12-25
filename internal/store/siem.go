package store

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// O envio ao SIEM (migração 0145, docs/siem.md).

// SecurityEvent é um evento de segurança que não é ação de ninguém: do computador, da rede ou do próprio servidor.
type SecurityEvent struct {
	ID        int64
	At        time.Time
	Action    string // ex.: maquina.registrar
	MachineID string
	Target    string // o nome do computador, ou o que foi atingido
	Detail    string
	Remote    string
	RequestID string
}

func (e *SecurityEvent) clip() {
	e.Action, e.MachineID, e.Target = clipText(e.Action, maxAuditText), clipText(e.MachineID, maxAuditText), clipText(e.Target, maxAuditText)
	e.Remote, e.RequestID, e.Detail = clipText(e.Remote, maxAuditText), clipText(e.RequestID, maxAuditText), clipText(e.Detail, maxAuditDetail)
}

// SIEMState: até onde o envio já foi, e como está.
type SIEMState struct {
	AuditID, SecurityID int64
	Sent                int64
	SentAt              *time.Time
	Failing             *time.Time // desde quando não consegue; nil: está bem
	Problem             string
}

// siemLag: o que foi gravado há menos do que isto espera a próxima passada. Duas gravações ao mesmo tempo podem aparecer fora da ordem dos números, e a
// que aparecesse depois ficaria para trás.
const siemLag = 2 * time.Second

// keepSecurityEvents: quanto um evento espera pelo SIEM fora do ar.
const keepSecurityEvents = 7 * 24 * time.Hour

// RecordSecurity guarda um evento para o envio.
func (p *Postgres) RecordSecurity(ctx context.Context, e SecurityEvent) error {
	e.clip()
	_, err := p.pool.Exec(ctx, `INSERT INTO security_events (at, action, machine_id, target, detail, remote, request_id) VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		e.At, e.Action, e.MachineID, e.Target, e.Detail, e.Remote, e.RequestID)
	return err
}

// SecurityEventsAfter: os seguintes ao de número id, do mais antigo para o mais novo.
func (p *Postgres) SecurityEventsAfter(ctx context.Context, id int64, limit int) ([]SecurityEvent, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, at, action, machine_id, target, detail, remote, request_id FROM security_events
		WHERE id > $1 AND recorded_at < clock_timestamp() - $3::interval ORDER BY id LIMIT $2`, id, limit, siemLag)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e SecurityEvent, err error) {
		err = r.Scan(&e.ID, &e.At, &e.Action, &e.MachineID, &e.Target, &e.Detail, &e.Remote, &e.RequestID)
		e.At = e.At.UTC()
		return e, err
	})
}

// AuditEventsAfter: os da trilha seguintes ao de número id, do mais antigo para o mais novo. A trilha grava um de cada vez: não há o que esperar.
func (p *Postgres) AuditEventsAfter(ctx context.Context, id int64, limit int) ([]AuditEvent, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT id, at, username, source, action, target, detail, remote, request_id, prev_hash, hash FROM audit_events WHERE id > $1 ORDER BY id LIMIT $2`, id, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (e AuditEvent, err error) {
		err = r.Scan(&e.ID, &e.At, &e.Username, &e.Source, &e.Action, &e.Target, &e.Detail, &e.Remote, &e.RequestID, &e.PrevHash, &e.Hash)
		e.At = e.At.UTC()
		return e, err
	})
}

// SIEMState lê como está o envio. ok falso: nunca foi ligado.
func (p *Postgres) SIEMState(ctx context.Context) (s SIEMState, ok bool, err error) {
	err = p.pool.QueryRow(ctx, `SELECT audit_id, security_id, sent, sent_at, failing, problem FROM siem_state`).
		Scan(&s.AuditID, &s.SecurityID, &s.Sent, &s.SentAt, &s.Failing, &s.Problem)
	if errors.Is(err, pgx.ErrNoRows) {
		return s, false, nil
	}
	s.SentAt, s.Failing = utc(s.SentAt), utc(s.Failing)
	return s, err == nil, err
}

// StartSIEM começa o envio daqui para a frente: o que já passou não vai. Já começado, não muda nada.
func (p *Postgres) StartSIEM(ctx context.Context) error {
	_, err := p.pool.Exec(ctx, `
		INSERT INTO siem_state (audit_id, security_id)
		SELECT (SELECT coalesce(max(id), 0) FROM audit_events), (SELECT coalesce(max(id), 0) FROM security_events)
		ON CONFLICT DO NOTHING`)
	return err
}

// SaveSIEM guarda até onde foi, e como está.
func (p *Postgres) SaveSIEM(ctx context.Context, s SIEMState) error {
	_, err := p.pool.Exec(ctx, `UPDATE siem_state SET audit_id = $1, security_id = $2, sent = $3, sent_at = $4, failing = $5, problem = $6`,
		s.AuditID, s.SecurityID, s.Sent, s.SentAt, s.Failing, clipText(s.Problem, maxAuditDetail))
	return err
}

// StopSIEM esquece até onde foi, e o que estava na fila: ligado de novo, começa daquela hora.
func (p *Postgres) StopSIEM(ctx context.Context) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM siem_state`); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `DELETE FROM security_events`)
		return err
	})
}

// PruneSecurity apaga os eventos que já foram, e os que esperaram demais.
func (p *Postgres) PruneSecurity(ctx context.Context, sent int64, now time.Time) error {
	_, err := p.pool.Exec(ctx, `DELETE FROM security_events WHERE id <= $1 AND recorded_at < $2 OR recorded_at < $3`, sent, now.Add(-time.Hour), now.Add(-keepSecurityEvents))
	return err
}

// --- Memória -------------------------------------------------------------------------

func (m *Memory) RecordSecurity(_ context.Context, e SecurityEvent) error {
	e.clip()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.securitySeq++
	e.ID, e.At = m.securitySeq, e.At.UTC()
	m.security = append(m.security, e)
	return nil
}

func (m *Memory) SecurityEventsAfter(_ context.Context, id int64, limit int) ([]SecurityEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []SecurityEvent{}
	for _, e := range m.security {
		if e.ID > id && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) AuditEventsAfter(_ context.Context, id int64, limit int) ([]AuditEvent, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []AuditEvent{}
	for _, e := range m.audit {
		if e.ID > id && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

func (m *Memory) SIEMState(context.Context) (SIEMState, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	if m.siem == nil {
		return SIEMState{}, false, nil
	}
	return *m.siem, true, nil
}

func (m *Memory) StartSIEM(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.siem == nil {
		m.siem = &SIEMState{AuditID: m.auditSeq, SecurityID: m.securitySeq}
	}
	return nil
}

func (m *Memory) SaveSIEM(_ context.Context, s SIEMState) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.siem != nil {
		s.Problem = clipText(s.Problem, maxAuditDetail)
		m.siem = &s
	}
	return nil
}

func (m *Memory) StopSIEM(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.siem, m.security = nil, nil
	return nil
}

func (m *Memory) PruneSecurity(_ context.Context, sent int64, now time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.security = slices.DeleteFunc(m.security, func(e SecurityEvent) bool {
		return e.ID <= sent && e.At.Before(now.Add(-time.Hour)) || e.At.Before(now.Add(-keepSecurityEvents))
	})
	return nil
}
