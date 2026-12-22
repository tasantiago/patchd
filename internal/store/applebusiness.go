package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/protocol"
)

const appleBusinessLock int64 = 7_243_042_030

var _ ab.Repository = (*Postgres)(nil)

func (p *Postgres) Integration(ctx context.Context) (ab.Integration, error) {
	c := ab.DefaultIntegration()
	var raw []byte
	err := p.pool.QueryRow(ctx, `SELECT revision, configuration, sealed_key, sealed_webhook_secret FROM apple_business_integrations WHERE id=1`).Scan(&c.Revision, &raw, &c.SealedKey, &c.SealedWebhookSecret)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	rev, key, web := c.Revision, c.SealedKey, c.SealedWebhookSecret
	err = json.Unmarshal(raw, &c)
	c.Revision, c.SealedKey, c.SealedWebhookSecret = rev, key, web
	c.HasCredentials = len(key) > 0
	return c, err
}

func (p *Postgres) SaveIntegration(ctx context.Context, c ab.Integration, revision int64, by string) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, appleBusinessLock+1); err != nil {
		return err
	}
	var current int64
	var currentConfig, currentKey []byte
	err = tx.QueryRow(ctx, `SELECT revision,configuration,sealed_key FROM apple_business_integrations WHERE id=1 FOR UPDATE`).Scan(&current, &currentConfig, &currentKey)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if current != revision {
		return ab.ErrConflict
	}
	if len(currentConfig) > 0 {
		var state ab.Integration
		if err = json.Unmarshal(currentConfig, &state); err != nil {
			return err
		}
		c.LastSync, c.NextSync, c.LastError = state.LastSync, state.NextSync, state.LastError
		if bytes.Equal(currentKey, c.SealedKey) && c.ClientID == state.ClientID && c.KeyID == state.KeyID {
			c.AuthenticatedAt = state.AuthenticatedAt
		}
	}
	c.Revision = revision + 1
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `INSERT INTO apple_business_integrations(id,revision,configuration,sealed_key,sealed_webhook_secret) VALUES(1,$1,$2,$3,$4)
	 ON CONFLICT(id) DO UPDATE SET revision=EXCLUDED.revision, configuration=EXCLUDED.configuration,sealed_key=EXCLUDED.sealed_key,sealed_webhook_secret=EXCLUDED.sealed_webhook_secret,updated_at=now()`, c.Revision, raw, c.SealedKey, c.SealedWebhookSecret)
	if err != nil {
		return err
	}
	if err = appleAudit(ctx, tx, ab.Audit{At: time.Now().UTC(), By: by, Operation: "configure", Target: "integration", Result: "saved"}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) Snapshot(ctx context.Context) (ab.Snapshot, error) {
	s := ab.Snapshot{Devices: []ab.Device{}, Blueprints: []ab.Blueprint{}, Configurations: []ab.Resource{}}
	tx, err := p.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return s, err
	}
	defer tx.Rollback(ctx)
	rows, err := tx.Query(ctx, `SELECT d.observation,d.machine_id,i.report->'os',greatest(i.collected_at,m.inventory_confirmed_at),coalesce(m.credential_hash IS NOT NULL,false),coalesce(i.management_source,''),coalesce(m.retired_at IS NOT NULL,false) FROM apple_business_devices d LEFT JOIN machines m ON m.id=d.machine_id LEFT JOIN inventory_reports i ON i.id=m.current_inventory_id WHERE d.org_id IS NOT NULL OR d.mdm_id IS NOT NULL OR d.machine_id IS NOT NULL ORDER BY d.serial,d.id`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var raw []byte
		var machine *string
		var report []byte
		var collected *time.Time
		var hasAgent bool
		var source string
		var retired bool
		if err = rows.Scan(&raw, &machine, &report, &collected, &hasAgent, &source, &retired); err != nil {
			rows.Close()
			return s, err
		}
		var d ab.Device
		if err = json.Unmarshal(raw, &d); err != nil {
			rows.Close()
			return s, err
		}
		d.MachineID = ""
		if machine != nil {
			d.MachineID = *machine
		}
		d.Agent = nil
		d.HasAgent = hasAgent
		d.Retired = retired
		if hasAgent && source == "patchd_agent" && collected != nil {
			var osInfo protocol.OSInfo
			if json.Unmarshal(report, &osInfo) == nil && osInfo.Family == "darwin" {
				d.Agent = &ab.Evidence{Version: osInfo.Version, Build: osInfo.Build, Source: "patchd_agent", ObservedAt: *collected}
			}
		}
		s.Devices = append(s.Devices, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return s, err
	}
	// Project agent-only Macs into the same view without inventing Apple IDs or
	// creating another general-inventory machine. A later import can reuse this ID.
	rows, err = tx.Query(ctx, `SELECT m.id,i.hostname,i.hw_manufacturer,i.hw_model,i.hw_serial,i.os_version,i.report->'os',greatest(i.collected_at,m.inventory_confirmed_at) FROM machines m JOIN inventory_reports i ON i.id=m.current_inventory_id WHERE i.os_family='darwin' AND m.credential_hash IS NOT NULL AND m.retired_at IS NULL AND NOT EXISTS(SELECT 1 FROM apple_business_devices d WHERE d.machine_id=m.id) ORDER BY m.id`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var id, name, manufacturer, model, serial, version string
		var raw []byte
		var at time.Time
		if err = rows.Scan(&id, &name, &manufacturer, &model, &serial, &version, &raw, &at); err != nil {
			rows.Close()
			return s, err
		}
		var osInfo protocol.OSInfo
		if err = json.Unmarshal(raw, &osInfo); err != nil {
			rows.Close()
			return s, err
		}
		d := ab.Device{ID: "agent:" + id, MachineID: id, Name: name, Model: model, ModelID: model, Serial: ab.NormalizeSerial(serial), Family: "Mac", Platform: "macOS", Source: "patchd_agent", HasAgent: true, SyncedAt: at, Agent: &ab.Evidence{Version: version, Build: osInfo.Build, Source: "patchd_agent", ObservedAt: at}}
		if !strings.Contains(strings.ToLower(manufacturer), "apple") {
			d.Conflict = "fabricante do agente não confirma hardware Apple; associação deve ser conferida"
		}
		s.Devices = append(s.Devices, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return s, err
	}
	rows, err = tx.Query(ctx, `SELECT observation,authorized,created_by_patchd,policy_metadata,present FROM apple_business_blueprints ORDER BY id`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var raw []byte
		var b ab.Blueprint
		var auth, created bool
		var metadata string
		var present bool
		if err = rows.Scan(&raw, &auth, &created, &metadata, &present); err != nil {
			rows.Close()
			return s, err
		}
		if err = json.Unmarshal(raw, &b); err != nil {
			rows.Close()
			return s, err
		}
		b.Authorized, b.CreatedByPatchD, b.PolicyMetadata = auth, created, metadata
		b.Present = present
		s.Blueprints = append(s.Blueprints, b)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return s, err
	}
	rows, err = tx.Query(ctx, `SELECT resource FROM apple_business_configurations WHERE present ORDER BY id`)
	if err != nil {
		return s, err
	}
	for rows.Next() {
		var raw []byte
		var r ab.Resource
		if err = rows.Scan(&raw); err != nil {
			rows.Close()
			return s, err
		}
		if err = json.Unmarshal(raw, &r); err != nil {
			rows.Close()
			return s, err
		}
		s.Configurations = append(s.Configurations, r)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return s, err
	}
	return s, tx.Commit(ctx)
}

func (p *Postgres) SaveSnapshot(ctx context.Context, s ab.Snapshot, revision int64, run ab.SyncRun) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	// Also serialize with agent enrollment: an Apple-only inventory cannot race it.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, enrollLockID); err != nil {
		return err
	}
	var jobState string
	if err = tx.QueryRow(ctx, `SELECT state FROM apple_business_sync_jobs WHERE id=$1 FOR UPDATE`, run.ID).Scan(&jobState); err != nil {
		return err
	}
	if jobState != "running" {
		return ab.ErrConflict
	}
	var current int64
	var conf []byte
	if err = tx.QueryRow(ctx, `SELECT revision,configuration FROM apple_business_integrations WHERE id=1 FOR UPDATE`).Scan(&current, &conf); err != nil {
		return err
	}
	if current != revision {
		return ab.ErrConflict
	}
	var policyConfig ab.Integration
	if err = json.Unmarshal(conf, &policyConfig); err != nil {
		return err
	}
	run.New, run.Updated, run.Unchanged = 0, 0, 0
	for i := range s.Devices {
		d := &s.Devices[i]
		var previous []byte
		var currentMachine *string
		var manual bool
		var exception []byte
		previousErr := tx.QueryRow(ctx, `SELECT observation,machine_id,manual_link,local_exception FROM apple_business_devices WHERE id=$1 FOR UPDATE`, d.ID).Scan(&previous, &currentMachine, &manual, &exception)
		if previousErr != nil && !errors.Is(previousErr, pgx.ErrNoRows) {
			return previousErr
		}
		if len(exception) > 0 && string(exception) != "null" {
			var exc ab.Exception
			if err = json.Unmarshal(exception, &exc); err != nil {
				return err
			}
			d.Exception = &exc
		} else {
			d.Exception = nil
		}
		if previousErr == nil && currentMachine == nil && d.Source == "patchd_agent" && d.OrgID == "" && d.MDMID == "" {
			continue
		}
		if currentMachine != nil {
			d.MachineID = *currentMachine
		}
		if manual && currentMachine != nil {
			d.MachineID = *currentMachine
			if strings.HasPrefix(d.Conflict, "número de série duplicado") {
				d.Conflict = ""
			}
		}
		if err = p.appleCorrelate(ctx, tx, d); err != nil {
			return err
		}
		evaluated := time.Now().UTC()
		if run.FinishedAt != nil {
			evaluated = *run.FinishedAt
		}
		d.Evaluation = ab.Evaluate(*d, policyConfig.Policy, evaluated)
		raw, e := json.Marshal(d)
		if e != nil {
			return e
		}
		_, err = tx.Exec(ctx, `INSERT INTO apple_business_devices(id,org_id,mdm_id,machine_id,serial,observation) VALUES($1,$2,$3,$4,$5,$6)
		 ON CONFLICT(id) DO UPDATE SET org_id=EXCLUDED.org_id,mdm_id=EXCLUDED.mdm_id,machine_id=EXCLUDED.machine_id,serial=EXCLUDED.serial,observation=EXCLUDED.observation,updated_at=now()`, d.ID, nullable(d.OrgID), nullable(d.MDMID), nullable(d.MachineID), d.Serial, raw)
		if err != nil {
			return err
		}
		changed := true
		if previousErr == nil {
			var old ab.Device
			if e = json.Unmarshal(previous, &old); e != nil {
				return e
			}
			changed = ab.ObservationDigest(old) != ab.ObservationDigest(*d)
			if changed {
				run.Updated++
			} else {
				run.Unchanged++
			}
		} else {
			run.New++
		}
		if changed {
			if _, err = tx.Exec(ctx, `INSERT INTO apple_business_device_history(device_id,observed_at,observation) VALUES($1,$2,$3)`, d.ID, d.SyncedAt, raw); err != nil {
				return err
			}
		}
		eval, e := json.Marshal(d.Evaluation)
		if e != nil {
			return e
		}
		if _, err = tx.Exec(ctx, `INSERT INTO apple_business_compliance_history(device_id,evaluated_at,evaluation) VALUES($1,$2,$3)`, d.ID, d.Evaluation.At, eval); err != nil {
			return err
		}
	}
	if run.ConfigurationsComplete {
		if _, err = tx.Exec(ctx, `UPDATE apple_business_configurations SET present=false`); err != nil {
			return err
		}
	}
	for _, r := range s.Configurations {
		raw, e := json.Marshal(r)
		if e != nil {
			return e
		}
		if _, err = tx.Exec(ctx, `INSERT INTO apple_business_configurations(id,resource) VALUES($1,$2) ON CONFLICT(id) DO UPDATE SET resource=EXCLUDED.resource,present=true,updated_at=now()`, r.ID, raw); err != nil {
			return err
		}
	}
	if run.BlueprintsComplete {
		if _, err = tx.Exec(ctx, `UPDATE apple_business_blueprints SET present=false`); err != nil {
			return err
		}
	}
	for _, b := range s.Blueprints {
		raw, e := json.Marshal(b)
		if e != nil {
			return e
		}
		// Local authorization/metadata are deliberately untouched by synchronization.
		if _, err = tx.Exec(ctx, `INSERT INTO apple_business_blueprints(id,observation,present) VALUES($1,$2,$3) ON CONFLICT(id) DO UPDATE SET observation=EXCLUDED.observation,present=EXCLUDED.present,updated_at=now()`, b.ID, raw, b.Present); err != nil {
			return err
		}
		if !b.RelationsComplete {
			continue
		}
		if _, err = tx.Exec(ctx, `DELETE FROM apple_business_blueprint_devices WHERE blueprint_id=$1`, b.ID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `DELETE FROM apple_business_blueprint_configurations WHERE blueprint_id=$1`, b.ID); err != nil {
			return err
		}
		for _, id := range b.DeviceIDs {
			if _, err = tx.Exec(ctx, `INSERT INTO apple_business_blueprint_devices(blueprint_id,device_id) VALUES($1,$2)`, b.ID, id); err != nil {
				return err
			}
		}
		for _, r := range b.Configurations {
			if _, err = tx.Exec(ctx, `INSERT INTO apple_business_blueprint_configurations(blueprint_id,configuration_id) SELECT $1,id FROM apple_business_configurations WHERE id=$2`, b.ID, r.ID); err != nil {
				return err
			}
		}
	}
	var c ab.Integration
	if err = json.Unmarshal(conf, &c); err != nil {
		return err
	}
	c.LastSync = run.FinishedAt
	c.AuthenticatedAt = run.AuthenticatedAt
	c.LastError = ""
	if len(run.Errors) > 0 {
		c.LastError = run.Errors[0]
	}
	if run.FinishedAt != nil {
		next := run.FinishedAt.Add(time.Duration(c.SyncMinutes) * time.Minute)
		c.NextSync = &next
		if run.RetryAt != nil && run.RetryAt.After(next) {
			c.NextSync = run.RetryAt
		}
	}
	raw, err := json.Marshal(c)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE apple_business_integrations SET configuration=$1 WHERE id=1`, raw); err != nil {
		return err
	}
	if err = finishAppleSync(ctx, tx, run); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) StartSync(ctx context.Context, r ab.SyncRun) (int64, error) {
	raw, err := json.Marshal(r)
	if err != nil {
		return 0, err
	}
	var id int64
	err = p.pool.QueryRow(ctx, `UPDATE apple_business_sync_jobs SET state='running',started_at=$1,record=$2 WHERE id=(SELECT id FROM apple_business_sync_jobs WHERE state='queued' ORDER BY id LIMIT 1 FOR UPDATE) RETURNING id`, r.StartedAt, raw).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, err
	}
	err = p.pool.QueryRow(ctx, `INSERT INTO apple_business_sync_jobs(started_at,state,record) VALUES($1,'running',$2) RETURNING id`, r.StartedAt, raw).Scan(&id)
	return id, err
}

func (p *Postgres) QueueSync(ctx context.Context, by string) error {
	r := ab.SyncRun{StartedAt: time.Now().UTC(), State: "queued", By: by}
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `INSERT INTO apple_business_sync_jobs(started_at,state,record) VALUES($1,'queued',$2) ON CONFLICT(state) WHERE state='queued' DO NOTHING`, r.StartedAt, raw)
	if err != nil {
		return err
	}
	return p.Audit(ctx, ab.Audit{By: by, Operation: "request_sync", Result: "queued"})
}
func (p *Postgres) SyncRequested(ctx context.Context) (bool, error) {
	var yes bool
	err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM apple_business_sync_jobs WHERE state='queued')`).Scan(&yes)
	return yes, err
}

func finishAppleSync(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, r ab.SyncRun) error {
	raw, err := json.Marshal(r)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE apple_business_sync_jobs SET state=$2,finished_at=$3,record=$4 WHERE id=$1`, r.ID, r.State, r.FinishedAt, raw)
	return err
}

func (p *Postgres) FinishSync(ctx context.Context, r ab.SyncRun) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = finishAppleSync(ctx, tx, r); err != nil {
		return err
	}
	message := "sincronização não concluída"
	if len(r.Errors) > 0 {
		message = r.Errors[len(r.Errors)-1]
	}
	next := time.Now().UTC().Add(15 * time.Minute)
	if r.RetryAt != nil && r.RetryAt.After(next) {
		next = *r.RetryAt
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE apple_business_integrations SET configuration=jsonb_set(jsonb_set(configuration,'{last_error}',to_jsonb($1::text)),'{next_sync}',$2::jsonb) WHERE id=1`, message, raw); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) SyncHistory(ctx context.Context, limit int) ([]ab.SyncRun, error) {
	rows, err := p.pool.Query(ctx, `SELECT id,record,state,finished_at FROM apple_business_sync_jobs ORDER BY id DESC LIMIT $1`, min(max(limit, 1), 1000))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ab.SyncRun{}
	for rows.Next() {
		var raw []byte
		var r ab.SyncRun
		var id int64
		var state string
		var finished *time.Time
		if err = rows.Scan(&id, &raw, &state, &finished); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &r); err != nil {
			return nil, err
		}
		r.ID, r.State, r.FinishedAt = id, state, finished
		out = append(out, r)
	}
	return out, rows.Err()
}

// One session lock covers HTTP work without holding a database transaction open.
// The reserved connection is released even on cancellation or a process restart.
func (p *Postgres) WithAppleLock(ctx context.Context, fn func(context.Context) error) error {
	conn, err := p.pool.Acquire(ctx)
	if err != nil {
		return err
	}
	defer conn.Release()
	var locked bool
	if err = conn.QueryRow(ctx, `SELECT pg_try_advisory_lock($1)`, appleBusinessLock).Scan(&locked); err != nil {
		return err
	}
	if !locked {
		return ab.ErrBusy
	}
	defer func() {
		clean, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, e := conn.Exec(clean, `SELECT pg_advisory_unlock($1)`, appleBusinessLock); e != nil {
			_ = conn.Conn().Close(clean)
		}
	}()
	// Only this lock's owner can recover jobs left running by a terminated process.
	if _, err = conn.Exec(ctx, `UPDATE apple_business_sync_jobs SET state='interrupted',finished_at=now() WHERE state='running'`); err != nil {
		return err
	}
	for _, query := range []string{`DELETE FROM apple_business_sync_jobs WHERE finished_at<now()-interval '90 days'`, `DELETE FROM apple_business_audit_logs WHERE created_at<now()-interval '365 days'`, `DELETE FROM apple_business_compliance_history WHERE evaluated_at<now()-interval '365 days'`, `DELETE FROM apple_business_device_history WHERE observed_at<now()-interval '365 days'`, `DELETE FROM apple_business_webhook_events WHERE expires_at<now()`} {
		if _, err = conn.Exec(ctx, query); err != nil {
			return err
		}
	}
	work, cancel := context.WithCancel(ctx)
	defer cancel()
	done := make(chan struct{})
	// A lost reserved connection also loses its advisory lock. Cancel HTTP work
	// rather than letting an old worker continue alongside a new lock owner.
	go func() {
		defer close(done)
		ticker := time.NewTicker(5 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-work.Done():
				return
			case <-ticker.C:
				ping, stop := context.WithTimeout(work, 2*time.Second)
				err := conn.Conn().Ping(ping)
				stop()
				if err != nil {
					cancel()
					return
				}
			}
		}
	}()
	err = fn(work)
	cancel()
	<-done
	return err
}

func appleAudit(ctx context.Context, q interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, a ab.Audit) error {
	if a.At.IsZero() {
		a.At = time.Now().UTC()
	}
	raw, err := json.Marshal(a)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO apple_business_audit_logs(created_at,actor,operation,target,record) VALUES($1,$2,$3,$4,$5)`, a.At, a.By, a.Operation, a.Target, raw)
	return err
}
func (p *Postgres) Audit(ctx context.Context, a ab.Audit) error { return appleAudit(ctx, p.pool, a) }
func (p *Postgres) Audits(ctx context.Context, limit int) ([]ab.Audit, error) {
	rows, err := p.pool.Query(ctx, `SELECT id,record FROM apple_business_audit_logs ORDER BY id DESC LIMIT $1`, min(max(limit, 1), 1000))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ab.Audit{}
	for rows.Next() {
		var raw []byte
		var a ab.Audit
		var id int64
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &a); err != nil {
			return nil, err
		}
		a.ID = id
		out = append(out, a)
	}
	return out, rows.Err()
}

func (p *Postgres) AuthorizeBlueprint(ctx context.Context, id string, enabled bool, metadata, by string) error {
	if utf8.RuneCountInString(metadata) > 4000 { // em caracteres, como o maxlength do formulário
		return ab.UserError("metadados devem ter até 4000 caracteres")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE apple_business_blueprints SET authorized=$2,policy_metadata=$3 WHERE id=$1`, id, enabled, metadata)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ab.UserError("Blueprint não encontrado")
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: by, Operation: "authorize_blueprint", Target: id, Result: map[bool]string{true: "authorized", false: "read_only"}[enabled]}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) RecordBlueprint(ctx context.Context, b ab.Blueprint, by string) error {
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `INSERT INTO apple_business_blueprints(id,observation,authorized,created_by_patchd,policy_metadata) VALUES($1,$2,$3,$4,$5) ON CONFLICT(id) DO UPDATE SET observation=EXCLUDED.observation`, b.ID, raw, b.Authorized, b.CreatedByPatchD, b.PolicyMetadata)
	return err
}

func (p *Postgres) HasPermission(ctx context.Context, user, permission string) (bool, error) {
	var yes bool
	err := p.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM apple_business_permissions WHERE username=$1 AND permission=$2)`, user, permission).Scan(&yes)
	return yes, err
}
func (p *Postgres) SetPermissions(ctx context.Context, user string, permissions []string, by string) error {
	if user == "" || len(user) > 255 {
		return ab.UserError("usuário inválido")
	}
	valid := map[string]bool{}
	for _, p := range ab.Permissions {
		valid[p] = true
	}
	seen := map[string]bool{}
	for _, p := range permissions {
		if !valid[p] || seen[p] {
			return ab.UserError("permissão inválida ou repetida")
		}
		seen[p] = true
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `DELETE FROM apple_business_permissions WHERE username=$1`, user); err != nil {
		return err
	}
	for _, permission := range permissions {
		if _, err = tx.Exec(ctx, `INSERT INTO apple_business_permissions(username,permission) VALUES($1,$2)`, user, permission); err != nil {
			return err
		}
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: by, Operation: "permissions", Target: user, Result: "saved", To: permissions}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
