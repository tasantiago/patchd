package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

func (p *Postgres) AppleDeviceForMachine(ctx context.Context, id string) (ab.Device, bool, error) {
	var raw []byte
	var d ab.Device
	err := p.pool.QueryRow(ctx, `SELECT observation FROM apple_business_devices WHERE machine_id=$1`, id).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return d, false, nil
	}
	if err != nil {
		return d, false, err
	}
	err = json.Unmarshal(raw, &d)
	return d, err == nil, err
}

func (p *Postgres) RecordAuthentication(ctx context.Context, revision int64, at time.Time) error {
	raw, err := json.Marshal(at)
	if err != nil {
		return err
	}
	_, err = p.pool.Exec(ctx, `UPDATE apple_business_integrations SET configuration=jsonb_set(configuration,'{authenticated_at}',$2::jsonb) WHERE id=1 AND revision=$1`, revision, raw)
	return err
}
