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
)

// A entrega automática do que foi aprovado (docs/entrega-automatica.md): quais aprovações o servidor leva sozinho a cada computador, e os
// jobs que ela já criou. A decisão de criar outro é do internal/delivery.

// DeliveryAuthor aparece como autor dos jobs da entrega; o índice da migração 0139 é por ele.
const DeliveryAuthor = "entrega automática"

// DeliveryJob é um job que interessa à entrega.
type DeliveryJob struct {
	JobRow
	Unblocked *time.Time // o agente avisou que o que segurava o job adiado acabou
}

const deliveryColumns = `id, machine_id, type, state, created_by, created_at, not_before, not_after, delivered_at, finished_at, detail, payload, unblocked_at`

func collectDelivery(rows pgx.Rows, err error) ([]DeliveryJob, error) {
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (j DeliveryJob, err error) {
		err = r.Scan(&j.ID, &j.MachineID, &j.Type, &j.State, &j.CreatedBy, &j.CreatedAt, &j.NotBefore, &j.NotAfter, &j.DeliveredAt, &j.FinishedAt, &j.Detail, &j.Payload, &j.Unblocked)
		j.CreatedAt, j.NotAfter, j.NotBefore = j.CreatedAt.UTC(), j.NotAfter.UTC(), utc(j.NotBefore)
		j.DeliveredAt, j.FinishedAt, j.Unblocked = utc(j.DeliveredAt), utc(j.FinishedAt), utc(j.Unblocked)
		return j, err
	})
}

// DeliveryJobs: os jobs dos tipos dados num computador, do mais novo para o mais antigo: os em aberto, de qualquer autor, e os da entrega
// criados desde since. O que passou do prazo é encerrado antes, para um job perdido não segurar o próximo.
func (p *Postgres) DeliveryJobs(ctx context.Context, machineID string, types []string, since, now time.Time) ([]DeliveryJob, error) {
	if _, err := p.pool.Exec(ctx, `UPDATE jobs SET state = 'expirado', finished_at = $2, detail = 'prazo vencido sem resultado do agente'
		WHERE machine_id = $1 AND ((state = 'pendente' AND not_after <= $2) OR (state = 'entregue' AND not_after <= $3))`, machineID, now, now.Add(-jobs.ResultGrace)); err != nil {
		return nil, err
	}
	return collectDelivery(p.pool.Query(ctx, `SELECT `+deliveryColumns+` FROM jobs
		WHERE machine_id = $1 AND type = ANY($2) AND (state IN ('pendente', 'entregue') OR (created_by = $3 AND created_at >= $4))
		ORDER BY id DESC LIMIT 200`, machineID, types, DeliveryAuthor, since))
}

// FleetDeliveryJobs: os jobs que a entrega criou desde since, do tipo dado, no parque inteiro, do mais novo para o mais antigo; só os que têm
// mark escrito no pedido (vazio: todos).
func (p *Postgres) FleetDeliveryJobs(ctx context.Context, typ, mark string, since time.Time, limit int) ([]DeliveryJob, error) {
	return collectDelivery(p.pool.Query(ctx, `SELECT `+deliveryColumns+` FROM jobs
		WHERE created_by = 'entrega automática' AND type = $1 AND created_at >= $2 AND strpos(payload, $3) > 0 ORDER BY id DESC LIMIT $4`, typ, since, mark, limit))
}

// DeliveryResults: dos jobs que a entrega criou desde since, os que deram certo, falharam ou foram recusados, do mais novo para o mais antigo.
func (p *Postgres) DeliveryResults(ctx context.Context, types []string, since time.Time, limit int) ([]DeliveryJob, error) {
	return collectDelivery(p.pool.Query(ctx, `SELECT `+deliveryColumns+` FROM jobs
		WHERE created_by = 'entrega automática' AND type = ANY($1) AND created_at >= $2 AND state IN ('concluido', 'falhou', 'rejeitado')
		ORDER BY id DESC LIMIT $3`, types, since, limit))
}

// DeliveryStop: a entrega de uma aprovação parou sozinha, porque falhou em muitos computadores (internal/delivery). Fica gravada até alguém
// retomar.
type DeliveryStop struct {
	Failed int    `json:"failed"`
	Total  int    `json:"total"`
	Reason string `json:"reason"` // o motivo que mais se repete
}

// SetPatchDelivery liga (since) ou desliga (nil) a entrega das aprovações dadas; devolve quantas mudaram. A que já estava ligada fica com
// a data dela, a não ser que again peça para recomeçar (tentar de novo onde parou). Quem muda desfaz a parada.
func (p *Postgres) SetPatchDelivery(ctx context.Context, list []PatchApproval, since *time.Time, again bool) (int, error) {
	items, fixes := make([]string, len(list)), make([]string, len(list))
	for i, a := range list {
		items[i], fixes[i] = a.Item, a.FixedIn
	}
	tag, err := p.pool.Exec(ctx, `UPDATE patch_approvals a SET deliver_since = $3, deliver_stop = NULL
		FROM unnest($1::text[], $2::text[]) AS x(item, fixed_in)
		WHERE a.item = x.item AND a.fixed_in = x.fixed_in AND ($4 OR (a.deliver_since IS NULL) <> ($3::timestamptz IS NULL))`, items, fixes, since, again)
	return int(tag.RowsAffected()), err
}

// SetThirdPartyDelivery: o mesmo, de um programa de terceiros numa versão.
func (p *Postgres) SetThirdPartyDelivery(ctx context.Context, app, version string, since *time.Time, again bool) (bool, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE thirdparty_approvals SET deliver_since = $3, deliver_stop = NULL
		WHERE app_id = $1 AND version = $2 AND ($4 OR (deliver_since IS NULL) <> ($3::timestamptz IS NULL))`, app, version, since, again)
	return tag.RowsAffected() == 1, err
}

// StopPatchDelivery grava a parada das aprovações dadas (nil: desfaz). Só nas que ainda têm a entrega desde a data dada: se alguém retomou
// ou parou enquanto se olhavam os resultados, vale o que a pessoa fez.
func (p *Postgres) StopPatchDelivery(ctx context.Context, list []PatchApproval, stop *DeliveryStop) error {
	items, fixes, since := make([]string, len(list)), make([]string, len(list)), make([]*time.Time, len(list))
	for i, a := range list {
		items[i], fixes[i], since[i] = a.Item, a.FixedIn, a.DeliverSince
	}
	_, err := p.pool.Exec(ctx, `UPDATE patch_approvals a SET deliver_stop = $4
		FROM unnest($1::text[], $2::text[], $3::timestamptz[]) AS x(item, fixed_in, since)
		WHERE a.item = x.item AND a.fixed_in = x.fixed_in AND a.deliver_since = x.since`, items, fixes, since, stopJSON(stop))
	return err
}

// StopThirdPartyDelivery: o mesmo, de um programa numa versão.
func (p *Postgres) StopThirdPartyDelivery(ctx context.Context, a ThirdPartyApproval, stop *DeliveryStop) error {
	_, err := p.pool.Exec(ctx, `UPDATE thirdparty_approvals SET deliver_stop = $4 WHERE app_id = $1 AND version = $2 AND deliver_since = $3`,
		a.AppID, a.Version, a.DeliverSince, stopJSON(stop))
	return err
}

func stopJSON(stop *DeliveryStop) []byte {
	if stop == nil {
		return nil
	}
	b, _ := json.Marshal(stop)
	return b
}

// DeliveryChanged começa o detalhe do job que a entrega cancelou porque a aprovação mudou: ele não conta como tentativa.
const DeliveryChanged = "a aprovação mudou"

// CancelDeliveryJobs cancela os jobs da entrega que ainda não foram para o agente, dos tipos dados (os que esperam a janela): a aprovação
// mudou, e o próximo contato de cada computador refaz com o que continua valendo. app: só os desse programa.
func (p *Postgres) CancelDeliveryJobs(ctx context.Context, types []string, app string, now time.Time) (int, error) {
	tag, err := p.pool.Exec(ctx, `UPDATE jobs SET state = 'cancelado', finished_at = $3, detail = $4
		WHERE created_by = 'entrega automática' AND type = ANY($1) AND state = 'pendente' AND ($2 = '' OR (payload::jsonb)->'params'->>'app' = $2)`,
		types, app, now, DeliveryChanged)
	return int(tag.RowsAffected()), err
}

// Na memória, o mesmo.

func (m *Memory) DeliveryJobs(_ context.Context, machineID string, types []string, since, now time.Time) ([]DeliveryJob, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := []DeliveryJob{}
	for _, j := range slices.Backward(m.jobs) {
		if j.MachineID != machineID || !slices.Contains(types, j.Type) {
			continue
		}
		open := j.State == "pendente" || j.State == "entregue"
		if j.State == "pendente" && !j.NotAfter.After(now) || j.State == "entregue" && !j.NotAfter.After(now.Add(-jobs.ResultGrace)) {
			j.State, j.FinishedAt, j.Detail, open = "expirado", &now, "prazo vencido sem resultado do agente", false
		}
		if open || j.CreatedBy == DeliveryAuthor && !j.CreatedAt.Before(since) {
			out = append(out, m.delivery(j))
		}
	}
	slices.SortFunc(out, newestJob)
	return out, nil
}

func newestJob(a, b DeliveryJob) int { return cmp.Compare(b.ID, a.ID) }

func (m *Memory) delivery(j *memJob) DeliveryJob {
	d := DeliveryJob{JobRow: j.JobRow, Unblocked: j.unblockedAt}
	d.Payload = j.signed.Payload
	return d
}

func (m *Memory) FleetDeliveryJobs(_ context.Context, typ, mark string, since time.Time, limit int) ([]DeliveryJob, error) {
	return m.delivered(limit, func(j DeliveryJob) bool {
		return j.Type == typ && !j.CreatedAt.Before(since) && strings.Contains(j.Payload, mark)
	}), nil
}

func (m *Memory) DeliveryResults(_ context.Context, types []string, since time.Time, limit int) ([]DeliveryJob, error) {
	return m.delivered(limit, func(j DeliveryJob) bool {
		return slices.Contains(types, j.Type) && !j.CreatedAt.Before(since) && slices.Contains([]string{"concluido", "falhou", "rejeitado"}, j.State)
	}), nil
}

func (m *Memory) delivered(limit int, want func(j DeliveryJob) bool) []DeliveryJob {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []DeliveryJob{}
	for _, j := range m.jobs {
		if d := m.delivery(j); j.CreatedBy == DeliveryAuthor && want(d) {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, newestJob)
	return out[:min(len(out), limit)]
}

func (m *Memory) SetPatchDelivery(_ context.Context, list []PatchApproval, since *time.Time, again bool) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, x := range list {
		k := ApprovalKey(x.Item, x.FixedIn)
		if a, ok := m.approvals[k]; ok && (again || (a.DeliverSince == nil) != (since == nil)) {
			a.DeliverSince, a.Stop = since, nil
			m.approvals[k] = a
			n++
		}
	}
	return n, nil
}

func (m *Memory) SetThirdPartyDelivery(_ context.Context, app, version string, since *time.Time, again bool) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := TPApprovalKey(app, version)
	a, ok := m.tpApprovals[k]
	if !ok || !again && (a.DeliverSince == nil) == (since == nil) {
		return false, nil
	}
	a.DeliverSince, a.Stop = since, nil
	m.tpApprovals[k] = a
	return true, nil
}

func (m *Memory) StopPatchDelivery(_ context.Context, list []PatchApproval, stop *DeliveryStop) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, x := range list {
		k := ApprovalKey(x.Item, x.FixedIn)
		if a, ok := m.approvals[k]; ok && sameTime(a.DeliverSince, x.DeliverSince) {
			a.Stop = stop
			m.approvals[k] = a
		}
	}
	return nil
}

func (m *Memory) StopThirdPartyDelivery(_ context.Context, x ThirdPartyApproval, stop *DeliveryStop) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	k := TPApprovalKey(x.AppID, x.Version)
	if a, ok := m.tpApprovals[k]; ok && sameTime(a.DeliverSince, x.DeliverSince) {
		a.Stop = stop
		m.tpApprovals[k] = a
	}
	return nil
}

func sameTime(a, b *time.Time) bool { return a != nil && b != nil && a.Equal(*b) }

func (m *Memory) CancelDeliveryJobs(_ context.Context, types []string, app string, now time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, j := range m.jobs {
		if j.CreatedBy != DeliveryAuthor || j.State != "pendente" || !slices.Contains(types, j.Type) || app != "" && payloadApp(j.signed.Payload) != app {
			continue
		}
		j.State, j.FinishedAt, j.Detail = "cancelado", &now, DeliveryChanged
		n++
	}
	return n, nil
}

// payloadApp: o programa do job de terceiros.
func payloadApp(payload string) string {
	var p struct {
		Params struct {
			App string `json:"app"`
		} `json:"params"`
	}
	_ = json.NewDecoder(strings.NewReader(payload)).Decode(&p)
	return p.Params.App
}
