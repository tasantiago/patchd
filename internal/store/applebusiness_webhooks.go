package store

import (
	"context"
	"encoding/json"
	"time"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

func (p *Postgres) QueueAppleWebhook(ctx context.Context, id string, expiry time.Time) (bool, error) {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `INSERT INTO apple_business_webhook_events(delivery_id,expires_at) VALUES($1,$2) ON CONFLICT(delivery_id) DO NOTHING`, id, expiry)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	r := ab.SyncRun{StartedAt: time.Now().UTC(), State: "queued", By: "apple_webhook"}
	raw, err := json.Marshal(r)
	if err != nil {
		return false, err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO apple_business_sync_jobs(started_at,state,record) VALUES($1,'queued',$2) ON CONFLICT(state) WHERE state='queued' DO NOTHING`, r.StartedAt, raw); err != nil {
		return false, err
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: "apple_webhook", Operation: "webhook_received", Target: id, Result: "sync_queued"}); err != nil {
		return false, err
	}
	return true, tx.Commit(ctx)
}
