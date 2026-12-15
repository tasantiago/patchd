package store

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// DeviceLabel: o que o admin disse que um endereço da rede é (migração 0100).
type DeviceLabel struct {
	Key   string // mac:aa:bb:cc:dd:ee:ff ou ip:192.0.2.10
	Kind  string // um devclass.Kind
	Note  string
	SetBy string
	SetAt time.Time
}

// DeviceLabels: todas, pela chave.
func (p *Postgres) DeviceLabels(ctx context.Context) (map[string]DeviceLabel, error) {
	rows, err := p.pool.Query(ctx, `SELECT key, kind, note, set_by, set_at FROM device_labels`)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (DeviceLabel, error) {
		var l DeviceLabel
		err := r.Scan(&l.Key, &l.Kind, &l.Note, &l.SetBy, &l.SetAt)
		l.SetAt = l.SetAt.UTC()
		return l, err
	})
	if err != nil {
		return nil, err
	}
	out := make(map[string]DeviceLabel, len(list))
	for _, l := range list {
		out[l.Key] = l
	}
	return out, nil
}

// SetDeviceLabel grava (ou troca) a etiqueta.
func (p *Postgres) SetDeviceLabel(ctx context.Context, l DeviceLabel) error {
	_, err := p.pool.Exec(ctx, `INSERT INTO device_labels (key, kind, note, set_by, set_at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (key) DO UPDATE SET kind = $2, note = $3, set_by = $4, set_at = $5`, l.Key, l.Kind, l.Note, l.SetBy, l.SetAt)
	return err
}

// DeleteDeviceLabel apaga a etiqueta (o palpite automático volta).
func (p *Postgres) DeleteDeviceLabel(ctx context.Context, key string) (bool, error) {
	tag, err := p.pool.Exec(ctx, `DELETE FROM device_labels WHERE key = $1`, key)
	return tag.RowsAffected() > 0, err
}

func (m *Memory) DeviceLabels(ctx context.Context) (map[string]DeviceLabel, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make(map[string]DeviceLabel, len(m.devLabels))
	for k, v := range m.devLabels {
		out[k] = v
	}
	return out, nil
}

func (m *Memory) SetDeviceLabel(ctx context.Context, l DeviceLabel) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.devLabels == nil {
		m.devLabels = map[string]DeviceLabel{}
	}
	l.SetAt = l.SetAt.UTC()
	m.devLabels[l.Key] = l
	return nil
}

func (m *Memory) DeleteDeviceLabel(ctx context.Context, key string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.devLabels[key]
	delete(m.devLabels, key)
	return ok, nil
}
