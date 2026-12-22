package store

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/identity"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/protocol"
)

func appleEnrollmentCandidate(ctx context.Context, tx pgx.Tx, evidence protocol.IdentityEvidence, serial string) (string, error) {
	rows, err := tx.Query(ctx, `SELECT m.id,d.observation FROM apple_business_devices d JOIN machines m ON m.id=d.machine_id JOIN inventory_reports r ON r.id=m.current_inventory_id WHERE d.serial=$1 AND m.credential_hash IS NULL AND m.retired_at IS NULL AND r.os_family='darwin' FOR UPDATE OF m`, serial)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		var raw []byte
		if err = rows.Scan(&id, &raw); err != nil {
			return "", err
		}
		var d ab.Device
		if err = json.Unmarshal(raw, &d); err != nil {
			return "", err
		}
		if d.Conflict != "" {
			continue
		}
		macs := []string{}
		if d.Org != nil {
			macs = append(macs, d.Org.EthernetMAC...)
			macs = append(macs, d.Org.WiFiMAC)
		}
		if d.Details != nil {
			macs = append(macs, d.Details.EthernetMAC, d.Details.WiFiMAC)
		}
		known, present := map[string]bool{}, false
		for _, v := range macs {
			if m, e := net.ParseMAC(v); e == nil {
				known[m.String()] = true
			}
		}
		for _, v := range evidence.MACs {
			if m, e := net.ParseMAC(v); e == nil && known[m.String()] {
				present = true
			}
		}
		if len(known) > 0 && len(evidence.MACs) > 0 && !present {
			continue
		}
		ids = append(ids, id)
	}
	if err = rows.Err(); err != nil {
		return "", err
	}
	if len(ids) == 1 {
		return ids[0], nil
	}
	return "", nil
}

// A general-inventory merge keeps the provider attached to the surviving machine.
// Conflicting remote Apple identities are never silently combined or discarded.
func mergeAppleIdentity(ctx context.Context, tx pgx.Tx, source, target, by string) error {
	rows, err := tx.Query(ctx, `SELECT id,machine_id,(org_id IS NOT NULL OR mdm_id IS NOT NULL),observation FROM apple_business_devices WHERE machine_id=ANY($1::text[]) FOR UPDATE`, []string{source, target})
	if err != nil {
		return err
	}
	type record struct {
		id, machine string
		remote      bool
		raw         []byte
	}
	var src, dst *record
	for rows.Next() {
		var r record
		if err = rows.Scan(&r.id, &r.machine, &r.remote, &r.raw); err != nil {
			rows.Close()
			return err
		}
		if r.machine == source {
			value := r
			src = &value
		} else {
			value := r
			dst = &value
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	if src == nil {
		return nil
	}
	if dst != nil && src.remote && dst.remote {
		return ErrMergeApple
	}
	if dst != nil {
		orphan := dst
		if !src.remote {
			orphan = src
		}
		if _, err = tx.Exec(ctx, `UPDATE apple_business_devices SET machine_id=NULL WHERE id=$1`, orphan.id); err != nil {
			return err
		}
		if orphan == src {
			return appleAudit(ctx, tx, ab.Audit{By: by, Operation: "merge_agent_projection", Target: src.id, Result: "history_preserved", From: []string{source}, To: []string{target}})
		}
	}
	var d ab.Device
	if err = json.Unmarshal(src.raw, &d); err != nil {
		return err
	}
	d.MachineID = target
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE apple_business_devices SET machine_id=$2,manual_link=true,observation=$3 WHERE id=$1`, src.id, target, raw); err != nil {
		return err
	}
	return appleAudit(ctx, tx, ab.Audit{By: by, Operation: "merge_inventory_identity", Target: src.id, Result: "linked", From: []string{source}, To: []string{target}})
}

// Correlation uses normalized serial and platform/manufacturer validation. A name
// or IP address is never an identity key. Conflicts stay visible for manual review.
func (p *Postgres) appleCorrelate(ctx context.Context, tx pgx.Tx, d *ab.Device) error {
	if d.Serial == "" || d.Conflict != "" {
		return nil
	}
	if d.MachineID == "" {
		rows, err := tx.Query(ctx, `SELECT m.id,coalesce(r.os_family,''),coalesce(r.hw_manufacturer,'') FROM machines m LEFT JOIN inventory_reports r ON r.id=m.current_inventory_id WHERE upper(trim(m.serial))=$1 OR upper(trim(r.hw_serial))=$1 ORDER BY m.id`, d.Serial)
		if err != nil {
			return err
		}
		type candidate struct{ id, family, manufacturer string }
		var matches []candidate
		for rows.Next() {
			var c candidate
			if err = rows.Scan(&c.id, &c.family, &c.manufacturer); err != nil {
				rows.Close()
				return err
			}
			matches = append(matches, c)
		}
		rows.Close()
		if err = rows.Err(); err != nil {
			return err
		}
		if len(matches) > 1 {
			d.Conflict = "número de série corresponde a mais de um equipamento; associe manualmente"
			return nil
		}
		if len(matches) == 1 {
			c := matches[0]
			if !d.IsMac() || c.family != "darwin" || !strings.Contains(strings.ToLower(c.manufacturer), "apple") {
				d.Conflict = "número de série encontrado, mas plataforma/fabricante não confirmam a associação"
				return nil
			}
			d.MachineID = c.id
		} else {
			d.MachineID = identity.NewMachineID()
			seen := time.Unix(0, 0).UTC()
			if d.Details != nil && d.Details.LastCheckIn != nil {
				seen = *d.Details.LastCheckIn
			}
			if _, err = tx.Exec(ctx, `INSERT INTO machines(id,serial,last_seen_at) VALUES($1,$2,$3)`, d.MachineID, d.Serial, seen); err != nil {
				return err
			}
		}
	}
	var credential []byte
	var raw []byte
	var collected *time.Time
	err := tx.QueryRow(ctx, `SELECT m.credential_hash,CASE WHEN r.management_source='patchd_agent' THEN r.report->'os' ELSE NULL END,greatest(r.collected_at,m.inventory_confirmed_at) FROM machines m LEFT JOIN inventory_reports r ON r.id=m.current_inventory_id WHERE m.id=$1 FOR UPDATE OF m`, d.MachineID).Scan(&credential, &raw, &collected)
	if err != nil {
		return err
	}
	if len(credential) > 0 {
		d.HasAgent = true
		// Preserve the agent's richer inventory; attach it as a separate observation.
		var osInfo protocol.OSInfo
		if len(raw) > 0 && json.Unmarshal(raw, &osInfo) == nil && collected != nil && osInfo.Family == "darwin" {
			d.Agent = &ab.Evidence{Version: osInfo.Version, Build: osInfo.Build, Source: "patchd_agent", ObservedAt: *collected}
		}
		return nil
	}
	// Apple-only devices participate in the same general inventory. Collection time
	// means this server's observation; last_seen_at is only the device's MDM check-in.
	family, id, name := "", "", d.Platform
	if d.IsMac() {
		family, id, name = "darwin", "macos", "macOS"
	}
	rep := protocol.InventoryReport{SchemaVersion: protocol.InventorySchemaVersion, CollectedAt: d.SyncedAt,
		OS:       protocol.OSInfo{Family: family, ID: id, Name: name, Hostname: d.Name, Sources: []string{"apple_business"}},
		Hardware: &protocol.Hardware{Manufacturer: "Apple", Model: d.ModelID, SerialNumber: d.Serial, Sources: []string{"apple_business"}}}
	if rep.Hardware.Model == "" {
		rep.Hardware.Model = d.Model
	}
	if d.Details != nil {
		rep.OS.Version = d.Details.OSVersion
	}
	if rep.Hash, err = rep.ContentHash(); err != nil {
		return err
	}
	body, err := json.Marshal(rep)
	if err != nil {
		return err
	}
	var existingHash *string
	if err = tx.QueryRow(ctx, `SELECT r.hash FROM machines m LEFT JOIN inventory_reports r ON r.id=m.current_inventory_id WHERE m.id=$1`, d.MachineID).Scan(&existingHash); err != nil {
		return err
	}
	if existingHash == nil || *existingHash != rep.Hash {
		var reportID int64
		if err = tx.QueryRow(ctx, `INSERT INTO inventory_reports(machine_id,hash,schema_version,collected_at,hostname,os_family,os_name,os_version,report,hw_manufacturer,hw_model,hw_serial,management_source)
		 VALUES($1,$2,1,$3,$4,$5,$6,$7,$8,'Apple',$9,$10,'apple_business') RETURNING id`, d.MachineID, rep.Hash, rep.CollectedAt, d.Name, family, name, rep.OS.Version, body, rep.Hardware.Model, d.Serial).Scan(&reportID); err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `UPDATE machines SET current_inventory_id=$2 WHERE id=$1`, d.MachineID, reportID); err != nil {
			return err
		}
	}
	if d.Details != nil && d.Details.LastCheckIn != nil {
		_, err = tx.Exec(ctx, `UPDATE machines SET last_seen_at=greatest(last_seen_at,$2) WHERE id=$1`, d.MachineID, *d.Details.LastCheckIn)
	}
	return err
}

func (p *Postgres) LinkDevice(ctx context.Context, device, machine, by string) error {
	tx, err := p.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, enrollLockID); err != nil {
		return err
	}
	var raw []byte
	var old *string
	if err = tx.QueryRow(ctx, `SELECT observation,machine_id FROM apple_business_devices WHERE id=$1 FOR UPDATE`, device).Scan(&raw, &old); errors.Is(err, pgx.ErrNoRows) {
		return ab.UserError("dispositivo não encontrado")
	} else if err != nil {
		return err
	}
	var d ab.Device
	if err = json.Unmarshal(raw, &d); err != nil {
		return err
	}
	var family string
	var collision bool
	if err = tx.QueryRow(ctx, `SELECT coalesce(r.os_family,''),EXISTS(SELECT 1 FROM apple_business_devices d WHERE d.machine_id=m.id AND d.id<>$2) FROM machines m LEFT JOIN inventory_reports r ON r.id=m.current_inventory_id WHERE m.id=$1`, machine, device).Scan(&family, &collision); errors.Is(err, pgx.ErrNoRows) {
		return ab.UserError("equipamento não encontrado no PatchD: confira o ID completo")
	} else if err != nil {
		return err
	}
	if collision || d.IsMac() && family != "darwin" {
		return ab.UserError("equipamento já associado ou com plataforma divergente")
	}
	if old != nil && *old != machine {
		var credential []byte
		if err = tx.QueryRow(ctx, `SELECT credential_hash FROM machines WHERE id=$1`, *old).Scan(&credential); err != nil {
			return err
		}
		if len(credential) > 0 {
			return ab.UserError("o vínculo atual tem agente; confira as identidades antes de substituir")
		}
		// Keep the previous Apple-only history, outside the active fleet.
		if _, err = tx.Exec(ctx, `UPDATE machines SET retired_at=coalesce(retired_at,now()) WHERE id=$1`, *old); err != nil {
			return err
		}
	}
	d.MachineID, d.Conflict = machine, ""
	raw, err = json.Marshal(d)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `UPDATE apple_business_devices SET machine_id=$2,observation=$3,manual_link=true WHERE id=$1`, device, machine, raw); err != nil {
		return err
	}
	if err = appleAudit(ctx, tx, ab.Audit{By: by, Operation: "manual_link", Target: device, Result: "linked", To: []string{machine}}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
