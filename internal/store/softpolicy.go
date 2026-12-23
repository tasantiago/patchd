package store

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/softpolicy"
	"github.com/tasantiago/patchd/internal/texto"
)

// Programas não autorizados (migração 0106, docs/programas-nao-autorizados.md).

// ErrRuleExists: a lista já tem esta regra.
var ErrRuleExists = errors.New("a lista já tem esta regra")

// SoftwareRule é a regra com quem a pôs.
type SoftwareRule struct {
	softpolicy.Rule
	CreatedBy string
	CreatedAt time.Time
}

// SoftwareFinding: um programa de uma regra, numa máquina.
type SoftwareFinding struct {
	ID        int64
	MachineID string
	Hostname  string // do inventário atual (só na leitura)
	RuleID    int64
	Software  protocol.Software // Name, Source, Publisher, Version, Scope, Uninstall, ProductCode e User
	AtRule    bool              // já estava lá quando a regra foi criada
	Allowed   bool              // a máquina tem exceção para a regra (só na leitura)
	FirstSeen time.Time
	LastSeen  time.Time
}

// SoftwareFindingFilter: os vazios não filtram.
type SoftwareFindingFilter struct {
	MachineID string
	RuleID    int64
	Since     time.Time // só os que apareceram depois disto (sem os que já estavam na regra nova)
}

// SoftwareRules: a lista, em ordem de nome.
func (p *Postgres) SoftwareRules(ctx context.Context) ([]SoftwareRule, error) {
	rows, err := p.pool.Query(ctx, `SELECT id, name, publisher, os, reason, created_by, created_at FROM software_rules ORDER BY lower(name), id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanSoftwareRule)
}

func scanSoftwareRule(r pgx.CollectableRow) (s SoftwareRule, err error) {
	err = r.Scan(&s.ID, &s.Name, &s.Publisher, &s.OS, &s.Reason, &s.CreatedBy, &s.CreatedAt)
	s.CreatedAt = s.CreatedAt.UTC()
	return s, err
}

// AddSoftwareRule põe a regra (já conferida por Rule.Clean). Repetida: ErrRuleExists.
func (p *Postgres) AddSoftwareRule(ctx context.Context, r SoftwareRule) (id int64, err error) {
	texto.CleanAll(&r)
	err = p.pool.QueryRow(ctx, `INSERT INTO software_rules (name, publisher, os, reason, created_by, created_at) VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		r.Name, r.Publisher, r.OS, r.Reason, r.CreatedBy, r.CreatedAt).Scan(&id)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == pgUniqueViolation {
		return 0, ErrRuleExists
	}
	return id, err
}

// DeleteSoftwareRule tira a regra, com as exceções e os achados dela.
func (p *Postgres) DeleteSoftwareRule(ctx context.Context, id int64) (SoftwareRule, bool, error) {
	rows, err := p.pool.Query(ctx, `DELETE FROM software_rules WHERE id = $1 RETURNING id, name, publisher, os, reason, created_by, created_at`, id)
	if err != nil {
		return SoftwareRule{}, false, err
	}
	r, err := pgx.CollectExactlyOneRow(rows, scanSoftwareRule)
	if errors.Is(err, pgx.ErrNoRows) {
		return SoftwareRule{}, false, nil
	}
	return r, err == nil, err
}

// SetSoftwareException autoriza (ou deixa de autorizar) a regra numa máquina. ok: a regra e a
// máquina existem.
func (p *Postgres) SetSoftwareException(ctx context.Context, ruleID int64, machineID string, allow bool, by string, at time.Time) (ok bool, err error) {
	if !allow {
		t, err := p.pool.Exec(ctx, `DELETE FROM software_exceptions WHERE rule_id = $1 AND machine_id = $2`, ruleID, machineID)
		return t.RowsAffected() > 0, err
	}
	t, err := p.pool.Exec(ctx, `
		INSERT INTO software_exceptions (rule_id, machine_id, created_by, created_at)
		SELECT r.id, m.id, $3, $4 FROM software_rules r, machines m WHERE r.id = $1 AND m.id = $2
		ON CONFLICT (rule_id, machine_id) DO UPDATE SET created_by = $3, created_at = $4`, ruleID, machineID, texto.Clean(by), at)
	return t.RowsAffected() > 0, err
}

// closedSession: o programa instalado só para uma conta sai do inventário com a sessão dela fechada, e volta quando
// ela entra. Enquanto a conta não aparece no inventário da máquina, o achado dela fica, até isto depois da última
// vez: sem isso, ele seria novidade, com aviso, toda manhã.
const closedSession = 30 * 24 * time.Hour

// SaveSoftwareFindings troca os achados da máquina (ou, com machineID vazio, os do parque todo)
// pelos da lista: quem continua mantém a data em que apareceu; quem saiu, some (menos o de uma conta
// com a sessão fechada: closedSession). A regra que foi tirada no meio é ignorada. Devolve quantos são novos.
func (p *Postgres) SaveSoftwareFindings(ctx context.Context, machineID string, list []SoftwareFinding, at time.Time) (added int, err error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	b := &pgx.Batch{}
	for _, f := range list {
		texto.CleanAll(&f.Software)
		s := f.Software
		b.Queue(`
			INSERT INTO software_findings (machine_id, rule_id, name, source, publisher, version, scope, uninstall, product_code, user_name, at_rule, first_seen, last_seen)
			SELECT m.id, r.id, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $12 FROM machines m, software_rules r WHERE m.id = $1 AND r.id = $2
			ON CONFLICT (machine_id, rule_id, name, source) DO UPDATE SET publisher = $5, version = $6, scope = $7, uninstall = $8, product_code = $9, user_name = $10,
				last_seen = greatest(software_findings.last_seen, $12)
			RETURNING xmax = 0`, f.MachineID, f.RuleID, s.Name, s.Source, s.Publisher, s.Version, s.Scope, s.Uninstall, s.ProductCode, s.User, f.AtRule, at)
	}
	if len(list) > 0 {
		res := tx.SendBatch(ctx, b)
		for range list {
			var isNew bool
			switch err := res.QueryRow().Scan(&isNew); {
			case errors.Is(err, pgx.ErrNoRows): // a regra ou a máquina saiu no meio
			case err != nil:
				_ = res.Close()
				return 0, err
			case isNew:
				added++
			}
		}
		if err := res.Close(); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM software_findings f WHERE ($1 = '' OR f.machine_id = $1) AND f.last_seen < $2
			AND NOT (f.scope = 'user' AND f.user_name <> '' AND f.last_seen > $3 AND NOT EXISTS (
				SELECT 1 FROM machines m JOIN inventory_reports i ON i.id = m.current_inventory_id
				CROSS JOIN LATERAL jsonb_array_elements(CASE WHEN jsonb_typeof(i.report->'software') = 'array' THEN i.report->'software' ELSE '[]'::jsonb END) s
				WHERE m.id = f.machine_id AND s->>'user' = f.user_name))`, machineID, at, at.Add(-closedSession)); err != nil {
		return 0, err
	}
	return added, tx.Commit(ctx)
}

// SoftwareFindings: os achados das máquinas do parque, dos mais novos para os mais antigos.
func (p *Postgres) SoftwareFindings(ctx context.Context, f SoftwareFindingFilter) ([]SoftwareFinding, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT f.id, f.machine_id, coalesce(i.hostname, ''), f.rule_id, f.name, f.source, f.publisher, f.version, f.scope, f.uninstall, f.product_code, f.user_name,
		       f.at_rule, x.rule_id IS NOT NULL, f.first_seen, f.last_seen
		FROM software_findings f JOIN machines m ON m.id = f.machine_id
		LEFT JOIN inventory_reports i ON i.id = m.current_inventory_id
		LEFT JOIN software_exceptions x ON x.rule_id = f.rule_id AND x.machine_id = f.machine_id
		WHERE m.retired_at IS NULL AND ($1 = '' OR f.machine_id = $1) AND ($2::bigint = 0 OR f.rule_id = $2) AND ($3::timestamptz IS NULL OR f.first_seen >= $3 AND NOT f.at_rule)
		ORDER BY f.first_seen DESC, f.id DESC`, f.MachineID, f.RuleID, nullTime(f.Since))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (o SoftwareFinding, err error) {
		s := &o.Software
		err = r.Scan(&o.ID, &o.MachineID, &o.Hostname, &o.RuleID, &s.Name, &s.Source, &s.Publisher, &s.Version, &s.Scope, &s.Uninstall, &s.ProductCode, &s.User,
			&o.AtRule, &o.Allowed, &o.FirstSeen, &o.LastSeen)
		o.FirstSeen, o.LastSeen = o.FirstSeen.UTC(), o.LastSeen.UTC()
		return o, err
	})
}

// memSoftPolicy: o mesmo, na memória.
type memSoftPolicy struct {
	seq      int64
	rules    []SoftwareRule
	allowed  map[string]bool // softKey
	findings []SoftwareFinding
}

func softKey(rule int64, machine string) string { return strconv.FormatInt(rule, 10) + "|" + machine }

func (m *Memory) SoftwareRules(context.Context) ([]SoftwareRule, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := append([]SoftwareRule{}, m.soft.rules...)
	slices.SortFunc(out, func(a, b SoftwareRule) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.ID, b.ID))
	})
	return out, nil
}

func (m *Memory) AddSoftwareRule(_ context.Context, r SoftwareRule) (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	texto.CleanAll(&r)
	for _, o := range m.soft.rules {
		if strings.EqualFold(o.Name, r.Name) && strings.EqualFold(o.Publisher, r.Publisher) && o.OS == r.OS {
			return 0, ErrRuleExists
		}
	}
	m.soft.seq++
	r.ID, r.CreatedAt = m.soft.seq, r.CreatedAt.UTC()
	m.soft.rules = append(m.soft.rules, r)
	return r.ID, nil
}

func (m *Memory) DeleteSoftwareRule(_ context.Context, id int64) (SoftwareRule, bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.soft.rules, func(r SoftwareRule) bool { return r.ID == id })
	if i < 0 {
		return SoftwareRule{}, false, nil
	}
	r := m.soft.rules[i]
	m.soft.rules = slices.Delete(m.soft.rules, i, i+1)
	m.soft.findings = slices.DeleteFunc(m.soft.findings, func(f SoftwareFinding) bool { return f.RuleID == id })
	return r, true, nil
}

func (m *Memory) SetSoftwareException(_ context.Context, ruleID int64, machineID string, allow bool, _ string, _ time.Time) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := softKey(ruleID, machineID)
	if !allow {
		had := m.soft.allowed[k]
		delete(m.soft.allowed, k)
		return had, nil
	}
	if m.machines[machineID] == nil || !slices.ContainsFunc(m.soft.rules, func(r SoftwareRule) bool { return r.ID == ruleID }) {
		return false, nil
	}
	if m.soft.allowed == nil {
		m.soft.allowed = map[string]bool{}
	}
	m.soft.allowed[k] = true
	return true, nil
}

func (m *Memory) SaveSoftwareFindings(_ context.Context, machineID string, list []SoftwareFinding, at time.Time) (added int, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	at = at.UTC()
	for _, f := range list {
		if m.machines[f.MachineID] == nil || !slices.ContainsFunc(m.soft.rules, func(r SoftwareRule) bool { return r.ID == f.RuleID }) {
			continue
		}
		texto.CleanAll(&f.Software)
		i := slices.IndexFunc(m.soft.findings, func(o SoftwareFinding) bool {
			return o.MachineID == f.MachineID && o.RuleID == f.RuleID && o.Software.Name == f.Software.Name && o.Software.Source == f.Software.Source
		})
		if i >= 0 {
			m.soft.findings[i].Software = f.Software
			if at.After(m.soft.findings[i].LastSeen) {
				m.soft.findings[i].LastSeen = at
			}
			continue
		}
		m.soft.seq++
		f.ID, f.FirstSeen, f.LastSeen = m.soft.seq, at, at
		m.soft.findings = append(m.soft.findings, f)
		added++
	}
	m.soft.findings = slices.DeleteFunc(m.soft.findings, func(f SoftwareFinding) bool {
		if machineID != "" && f.MachineID != machineID || !f.LastSeen.Before(at) {
			return false
		}
		inv := m.machines[f.MachineID].inventory
		closed := f.Software.Scope == "user" && f.Software.User != "" && f.LastSeen.After(at.Add(-closedSession)) &&
			(inv == nil || !slices.ContainsFunc(inv.Software, func(s protocol.Software) bool { return s.User == f.Software.User }))
		return !closed
	})
	return added, nil
}

func (m *Memory) SoftwareFindings(_ context.Context, f SoftwareFindingFilter) ([]SoftwareFinding, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []SoftwareFinding{}
	for _, o := range m.soft.findings {
		mm := m.machines[o.MachineID]
		if mm == nil || !mm.retiredAt.IsZero() || f.MachineID != "" && o.MachineID != f.MachineID || f.RuleID != 0 && o.RuleID != f.RuleID ||
			!f.Since.IsZero() && (o.AtRule || o.FirstSeen.Before(f.Since)) {
			continue
		}
		if mm.inventory != nil {
			o.Hostname = mm.inventory.OS.Hostname
		}
		o.Allowed = m.soft.allowed[softKey(o.RuleID, o.MachineID)]
		out = append(out, o)
	}
	slices.SortFunc(out, func(a, b SoftwareFinding) int {
		return cmp.Or(b.FirstSeen.Compare(a.FirstSeen), cmp.Compare(b.ID, a.ID))
	})
	return out, nil
}
