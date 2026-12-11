package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

func (p *Postgres) AppleDeviceHistory(ctx context.Context, id string, limit int) ([]ab.Device, error) {
	rows, err := p.pool.Query(ctx, `SELECT observation FROM apple_business_device_history WHERE device_id=$1 ORDER BY observed_at DESC,id DESC LIMIT $2`, id, min(max(limit, 1), 200))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ab.Device{}
	for rows.Next() {
		var raw []byte
		var d ab.Device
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

func (p *Postgres) SetAppleException(ctx context.Context, id, reason string, until *time.Time, by string) error {
	var exception *ab.Exception
	if until != nil {
		if utf8.RuneCountInString(strings.TrimSpace(reason)) < 3 || utf8.RuneCountInString(reason) > 400 || // em caracteres, como o formulário
			!until.After(time.Now()) || time.Until(*until) > 90*24*time.Hour {
			return errors.New("informe um motivo e uma validade futura de até 90 dias")
		}
		exception = &ab.Exception{Reason: reason, By: by, Until: *until}
	}
	raw, err := json.Marshal(exception)
	if err != nil {
		return err
	}
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE apple_business_devices SET local_exception=$2,observation=jsonb_set(observation,'{exception}',$2::jsonb),updated_at=now() WHERE id=$1`, id, raw)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return errors.New("dispositivo não encontrado")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO apple_business_device_history(device_id,observed_at,observation) SELECT id,now(),observation FROM apple_business_devices WHERE id=$1`, id); err != nil {
		return err
	}
	result := "removed"
	if until != nil {
		result = "authorized_until " + until.UTC().Format(time.RFC3339)
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: by, Operation: "compliance_exception", Target: id, Result: result}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
