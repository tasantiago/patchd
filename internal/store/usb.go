package store

import (
	"cmp"
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/texto"
)

// USBDevice é um disco USB visto num computador (migração 0132, docs/pen-drives.md).
type USBDevice struct {
	MachineID string
	protocol.USBDevice
}

// USBFilter: MachineID vazio, os computadores em uso; Since, os vistos desde então.
type USBFilter struct {
	MachineID string
	Since     time.Time
	Limit     int
}

// SaveUSBDevices junta o que o agente viu ao que já se sabia: a primeira e a última vez.
func (p *Postgres) SaveUSBDevices(ctx context.Context, machineID string, l []protocol.USBDevice) error {
	b := &pgx.Batch{}
	for _, d := range l {
		texto.CleanAll(&d)
		b.Queue(`
			INSERT INTO usb_devices (machine_id, name, serial, bytes, first_at, last_at) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (machine_id, serial, name) DO UPDATE SET bytes = CASE WHEN excluded.bytes > 0 THEN excluded.bytes ELSE usb_devices.bytes END,
				first_at = LEAST(usb_devices.first_at, excluded.first_at), last_at = GREATEST(usb_devices.last_at, excluded.last_at)`,
			machineID, d.Name, d.Serial, usbBytes(d.Bytes), d.FirstAt, d.LastAt)
	}
	return p.pool.SendBatch(ctx, b).Close()
}

// usbBytes: um tamanho absurdo, que não cabe no banco, é o mesmo que não saber.
func usbBytes(n uint64) uint64 {
	if n > 1<<60 {
		return 0
	}
	return n
}

// USBDevices: do visto por último para o mais antigo.
func (p *Postgres) USBDevices(ctx context.Context, f USBFilter) ([]USBDevice, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT u.machine_id, u.name, u.serial, u.bytes, u.first_at, u.last_at FROM usb_devices u JOIN machines m ON m.id = u.machine_id
		WHERE ($1 = '' AND m.retired_at IS NULL OR u.machine_id = $1) AND u.last_at >= $2
		ORDER BY u.last_at DESC, u.machine_id, u.serial, u.name LIMIT $3`, f.MachineID, f.Since, limitOr(f.Limit, 200))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (d USBDevice, err error) {
		var n int64
		err = r.Scan(&d.MachineID, &d.Name, &d.Serial, &n, &d.FirstAt, &d.LastAt)
		d.Bytes, d.FirstAt, d.LastAt = uint64(max(n, 0)), d.FirstAt.UTC(), d.LastAt.UTC()
		return d, err
	})
}

// mergeUSB: na mescla, o histórico segue com o equipamento.
func mergeUSB(ctx context.Context, tx interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}, source, target string) error {
	if _, err := tx.Exec(ctx, `
		INSERT INTO usb_devices (machine_id, name, serial, bytes, first_at, last_at) SELECT $2, name, serial, bytes, first_at, last_at FROM usb_devices WHERE machine_id = $1
		ON CONFLICT (machine_id, serial, name) DO UPDATE SET first_at = LEAST(usb_devices.first_at, excluded.first_at), last_at = GREATEST(usb_devices.last_at, excluded.last_at)`, source, target); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `DELETE FROM usb_devices WHERE machine_id = $1`, source)
	return err
}

// --- Memória --------------------------------------------------------------------------------

func (m *Memory) SaveUSBDevices(_ context.Context, machineID string, l []protocol.USBDevice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, d := range l {
		texto.CleanAll(&d)
		d.Bytes = usbBytes(d.Bytes)
		m.saveUSB(USBDevice{MachineID: machineID, USBDevice: d})
	}
	return nil
}

func (m *Memory) saveUSB(d USBDevice) {
	i := slices.IndexFunc(m.usb, func(o USBDevice) bool { return o.MachineID == d.MachineID && o.Serial == d.Serial && o.Name == d.Name })
	if i < 0 {
		m.usb = append(m.usb, d)
		return
	}
	o := &m.usb[i]
	o.Bytes = cmp.Or(d.Bytes, o.Bytes)
	if d.FirstAt.Before(o.FirstAt) {
		o.FirstAt = d.FirstAt
	}
	if d.LastAt.After(o.LastAt) {
		o.LastAt = d.LastAt
	}
}

func (m *Memory) USBDevices(_ context.Context, f USBFilter) ([]USBDevice, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := []USBDevice{}
	for _, d := range m.usb {
		mm := m.machines[d.MachineID]
		if f.MachineID == "" && (mm == nil || !mm.retiredAt.IsZero()) || f.MachineID != "" && d.MachineID != f.MachineID || d.LastAt.Before(f.Since) {
			continue
		}
		out = append(out, d)
	}
	slices.SortFunc(out, func(x, y USBDevice) int {
		return cmp.Or(y.LastAt.Compare(x.LastAt), cmp.Compare(x.MachineID, y.MachineID), cmp.Compare(x.Serial, y.Serial), cmp.Compare(x.Name, y.Name))
	})
	return out[:min(len(out), limitOr(f.Limit, 200))], nil
}

func (m *Memory) mergeUSB(source, target string) {
	old := m.usb
	m.usb = nil
	for _, d := range old {
		if d.MachineID == source {
			d.MachineID = target
		}
		m.saveUSB(d)
	}
}
