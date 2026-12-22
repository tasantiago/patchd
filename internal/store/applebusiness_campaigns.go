package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/campaign"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

var _ ab.CampaignRepository = (*Postgres)(nil)

func (p *Postgres) ChangeProviderCampaign(ctx context.Context, id int64, provider, from, to, by string) error {
	if provider != "apple_business" {
		return errors.New("provedor de campanha não suportado")
	}
	return p.ChangeAppleCampaign(ctx, id, from, to, by)
}

func (p *Postgres) AppleCampaigns(ctx context.Context) ([]campaign.Campaign, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+campaignCols+` FROM campaigns WHERE provider='apple_business' ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []campaign.Campaign{}
	for rows.Next() {
		c, e := scanCampaign(rows)
		if e != nil {
			return nil, e
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (p *Postgres) CreateAppleCampaign(ctx context.Context, c campaign.Campaign, devices []ab.CampaignDevice) (int64, error) {
	if c.Provider != "apple_business" || len(devices) == 0 || len(c.ProviderSpec) == 0 {
		return 0, ab.UserError("campanha Apple inválida")
	}
	projection, err := p.Snapshot(ctx)
	if err != nil {
		return 0, err
	}
	byID := map[string]ab.Device{}
	for _, d := range projection.Devices {
		byID[d.ID] = d
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, enrollLockID); err != nil {
		return 0, err
	}
	for _, target := range devices {
		d, ok := byID[target.DeviceID]
		if !ok {
			return 0, ab.ErrConflict
		}
		if d.Source != "patchd_agent" || d.OrgID != "" || d.MDMID != "" {
			continue
		}
		raw, e := json.Marshal(d)
		if e != nil {
			return 0, e
		}
		if _, err = tx.Exec(ctx, `INSERT INTO apple_business_devices(id,machine_id,serial,observation) VALUES($1,$2,$3,$4) ON CONFLICT(id) DO NOTHING`, d.ID, d.MachineID, d.Serial, raw); err != nil {
			return 0, err
		}
	}
	id, err := p.createCampaign(ctx, tx, c)
	if err != nil {
		return 0, err
	}
	if _, err = tx.Exec(ctx, `UPDATE campaigns SET provider='apple_business',provider_spec=$2 WHERE id=$1`, id, c.ProviderSpec); err != nil {
		return 0, err
	}
	for _, d := range devices {
		raw, e := json.Marshal(d)
		if e != nil {
			return 0, e
		}
		if _, err = tx.Exec(ctx, `INSERT INTO apple_business_campaign_devices(campaign_id,device_id,state,record) VALUES($1,$2,$3,$4)`, id, d.DeviceID, d.Status, raw); err != nil {
			return 0, err
		}
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: c.CreatedBy, Operation: "create_campaign", CampaignID: id, Result: "created"}); err != nil {
		return 0, err
	}
	return id, tx.Commit(ctx)
}

func (p *Postgres) AppleCampaignDevices(ctx context.Context, id int64) ([]ab.CampaignDevice, error) {
	rows, err := p.pool.Query(ctx, `SELECT record FROM apple_business_campaign_devices WHERE campaign_id=$1 ORDER BY device_id`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ab.CampaignDevice{}
	for rows.Next() {
		var raw []byte
		var d ab.CampaignDevice
		if err = rows.Scan(&raw); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &d); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (p *Postgres) SaveAppleCampaignDevice(ctx context.Context, id int64, d ab.CampaignDevice, from string) error {
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	tag, err := p.pool.Exec(ctx, `UPDATE apple_business_campaign_devices SET state=$3,record=$4,updated_at=now() WHERE campaign_id=$1 AND device_id=$2 AND state=$5 AND EXISTS(SELECT 1 FROM campaigns WHERE id=$1 AND state IN ('em_andamento','pausada') AND ($3<>'associacao_em_andamento' OR state='em_andamento') AND provider='apple_business')`, id, d.DeviceID, d.Status, raw, from)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ab.ErrConflict
	}
	return nil
}

func (p *Postgres) ChangeAppleCampaign(ctx context.Context, id int64, from, to, by string) error {
	if to != campaign.StateRunning && to != campaign.StatePaused && to != campaign.StateCanceled && to != campaign.StateDone {
		return ab.UserError("estado inválido")
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE campaigns SET state=$3,updated_at=now() WHERE id=$1 AND state=$2 AND provider='apple_business'`, id, from, to)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ab.ErrConflict
	}
	if to == campaign.StateCanceled {
		rows, e := tx.Query(ctx, `SELECT device_id,record FROM apple_business_campaign_devices WHERE campaign_id=$1 FOR UPDATE`, id)
		if e != nil {
			return e
		}
		var changed []ab.CampaignDevice
		for rows.Next() {
			var device string
			var raw []byte
			var d ab.CampaignDevice
			if e = rows.Scan(&device, &raw); e != nil {
				rows.Close()
				return e
			}
			if e = json.Unmarshal(raw, &d); e != nil {
				rows.Close()
				return e
			}
			if d.Status != ab.StatusUpdated && d.Status != ab.StatusException {
				d.Status = ab.StatusCancelled
				d.Reason = "acompanhamento cancelado; políticas e sistema permanecem como estão"
				changed = append(changed, d)
			}
		}
		rows.Close()
		if e = rows.Err(); e != nil {
			return e
		}
		for _, d := range changed {
			raw, e := json.Marshal(d)
			if e != nil {
				return e
			}
			if _, e = tx.Exec(ctx, `UPDATE apple_business_campaign_devices SET state=$3,record=$4,updated_at=now() WHERE campaign_id=$1 AND device_id=$2`, id, d.DeviceID, d.Status, raw); e != nil {
				return e
			}
		}
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: by, Operation: "campaign_state", CampaignID: id, Result: to, From: []string{from}, To: []string{to}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (p *Postgres) AppleCatalog(ctx context.Context) ([]ab.CatalogVersion, *time.Time, error) {
	var fetched *time.Time
	err := p.pool.QueryRow(ctx, `SELECT fetched_at FROM catalog_feeds WHERE source=$1`, FeedAppleGDMF).Scan(&fetched)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	rows, err := p.pool.Query(ctx, `SELECT product_version,build,posting_date,expiration_date,supported_devices FROM apple_versions WHERE extra='' ORDER BY posting_date DESC`)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	out := []ab.CatalogVersion{}
	for rows.Next() {
		var v ab.CatalogVersion
		if err = rows.Scan(&v.Version, &v.Build, &v.Posting, &v.Expiration, &v.Models); err != nil {
			return nil, nil, err
		}
		out = append(out, v)
	}
	return out, fetched, rows.Err()
}
