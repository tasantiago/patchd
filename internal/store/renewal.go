package store

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// MachineHardware: o que o plano de renovação (docs/renovacao.md) e as versões da BIOS (docs/bios-versoes.md) leem do inventário.
type MachineHardware struct {
	CPU                   string
	Memory                uint64
	Manufacturer, Model   string
	BIOSVersion, BIOSDate string // como o sistema informa
	// O Secure Boot e os certificados dele (docs/bios-certificados.md), como no protocol.Firmware.
	FirmwareMode, Certs, CertsError string
	SecureBoot                      *bool
}

// FleetHardware: o processador, a memória, o modelo e a BIOS de cada computador em uso. O relatório inteiro é lido: não é consulta para toda página.
func (p *Postgres) FleetHardware(ctx context.Context) (map[string]MachineHardware, error) {
	rows, err := p.pool.Query(ctx, `
		SELECT m.id, coalesce(h.hw->>'cpu_model', ''), coalesce((h.hw->>'memory_bytes')::numeric, 0)::bigint,
		       coalesce(h.hw->>'manufacturer', ''), coalesce(h.hw->>'model', ''), coalesce(h.hw->>'bios_version', ''), coalesce(h.hw->>'bios_date', ''),
		       coalesce(h.hw->'firmware'->>'mode', ''), coalesce(h.hw->'firmware'->>'secure_boot_certs', ''), coalesce(h.hw->'firmware'->>'secure_boot_certs_error', ''),
		       (h.hw->'firmware'->>'secure_boot')::boolean
		FROM machines m JOIN inventory_reports i ON i.id = m.current_inventory_id
		CROSS JOIN LATERAL (SELECT i.report->'hardware' AS hw OFFSET 0) h
		WHERE m.retired_at IS NULL`)
	if err != nil {
		return nil, err
	}
	out := map[string]MachineHardware{}
	var id, cpu, maker, model, bios, date, mode, certs, certsErr string
	var memory int64
	var secure *bool
	_, err = pgx.ForEachRow(rows, []any{&id, &cpu, &memory, &maker, &model, &bios, &date, &mode, &certs, &certsErr, &secure}, func() error {
		out[id] = MachineHardware{CPU: cpu, Memory: uint64(max(memory, 0)), Manufacturer: maker, Model: model, BIOSVersion: bios, BIOSDate: date,
			FirmwareMode: mode, Certs: certs, CertsError: certsErr, SecureBoot: cloneBool(secure)}
		return nil
	})
	return out, err
}

func (m *Memory) FleetHardware(context.Context) (map[string]MachineHardware, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := map[string]MachineHardware{}
	for id, mm := range m.machines {
		if inv := mm.inventory; mm.retiredAt.IsZero() && inv != nil && inv.Hardware != nil {
			h := inv.Hardware
			x := MachineHardware{CPU: h.CPUModel, Memory: h.MemoryBytes, Manufacturer: h.Manufacturer, Model: h.Model, BIOSVersion: h.BIOSVersion, BIOSDate: h.BIOSDate}
			if f := h.Firmware; f != nil {
				x.FirmwareMode, x.Certs, x.CertsError, x.SecureBoot = f.Mode, f.SecureBootCerts, f.SecureBootCertsError, cloneBool(f.SecureBoot)
			}
			out[id] = x
		}
	}
	return out, nil
}
