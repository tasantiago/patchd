package store

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
)

// VisionOneLock: a trava da sincronização com o Vision One (um servidor por vez).
const VisionOneLock = visionone.LockKey

// VisionOneConfig: a integração (a padrão, desligada, sem linha).
func (p *Postgres) VisionOneConfig(ctx context.Context) (visionone.Config, error) {
	c := visionone.DefaultConfig()
	var raw []byte
	err := p.pool.QueryRow(ctx, `SELECT enabled, region, sealed_token, interval_hours, updated_by, updated_at, sync_requested_at, last_sync_at, last_status
		FROM visionone_integration WHERE id = 1`).Scan(&c.Enabled, &c.Region, &c.SealedToken, &c.IntervalHours, &c.UpdatedBy, &c.UpdatedAt,
		&c.SyncRequested, &c.LastSync, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	_ = json.Unmarshal(raw, &c.Status)
	c.HasToken = len(c.SealedToken) > 0
	c.UpdatedAt = c.UpdatedAt.UTC()
	return c, nil
}

// SaveVisionOneConfig grava a integração; sealed nil mantém o token que estava.
func (p *Postgres) SaveVisionOneConfig(ctx context.Context, enabled bool, region string, interval int, sealed []byte, by string) error {
	if _, ok := visionone.RegionByID(region); !ok || interval < 1 || interval > 168 || by == "" {
		return errors.New("integração Vision One: região, intervalo (1 a 168 horas) ou autor inválidos")
	}
	_, err := p.pool.Exec(ctx, `INSERT INTO visionone_integration (id, enabled, region, sealed_token, interval_hours, updated_by, updated_at)
		VALUES (1, $1, $2, $3, $4, $5, now())
		ON CONFLICT (id) DO UPDATE SET enabled = $1, region = $2, sealed_token = coalesce($3, visionone_integration.sealed_token),
			interval_hours = $4, updated_by = $5, updated_at = now()`, enabled, region, sealed, interval, by)
	return err
}

// ClearVisionOneToken apaga o token (e desliga a integração).
func (p *Postgres) ClearVisionOneToken(ctx context.Context, by string) error {
	_, err := p.pool.Exec(ctx, `UPDATE visionone_integration SET sealed_token = NULL, enabled = false, updated_by = $1, updated_at = now() WHERE id = 1`, by)
	return err
}

// RequestVisionOneSync pede a sincronização (o laço a faz na próxima volta, em qualquer servidor).
func (p *Postgres) RequestVisionOneSync(ctx context.Context) error {
	tag, err := p.pool.Exec(ctx, `UPDATE visionone_integration SET sync_requested_at = now() WHERE id = 1`)
	if err == nil && tag.RowsAffected() == 0 {
		return errors.New("integração Vision One ainda não configurada")
	}
	return err
}

// SaveVisionOneSync troca, numa transação, o retrato das seções que deram certo e grava o
// estado. O vínculo com máquina que sumiu no meio fica vazio.
func (p *Postgres) SaveVisionOneSync(ctx context.Context, s visionone.SyncResult) error {
	return pgx.BeginFunc(ctx, p.pool, func(tx pgx.Tx) error {
		var ids []string
		for _, e := range s.Endpoints {
			if e.MachineID != "" {
				ids = append(ids, e.MachineID)
			}
		}
		for _, c := range s.CVEs {
			if c.MachineID != "" {
				ids = append(ids, c.MachineID)
			}
		}
		for _, r := range s.Risk {
			if r.MachineID != "" {
				ids = append(ids, r.MachineID)
			}
		}
		exists := map[string]bool{}
		if len(ids) > 0 {
			rows, err := tx.Query(ctx, `SELECT id FROM machines WHERE id = ANY($1)`, ids)
			if err != nil {
				return err
			}
			got, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return err
			}
			for _, id := range got {
				exists[id] = true
			}
		}
		mid := func(id string) any {
			if id == "" || !exists[id] {
				return nil
			}
			return id
		}
		// Cada seção num ponto de salvamento: a que o banco recusa volta atrás sozinha (com o
		// motivo no estado), e as outras são gravadas.
		section := func(sec *visionone.Section, fn func(pgx.Tx) error) error {
			return pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error {
				err := fn(sp)
				if err != nil && ctx.Err() == nil {
					sec.OK, sec.Error = false, "não gravada: "+err.Error()
				}
				return err
			})
		}
		if s.Endpoints != nil {
			_ = section(&s.Status.Endpoints, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `DELETE FROM visionone_endpoints`); err != nil {
					return err
				}
				seen := map[string]bool{}
				rows := make([][]any, 0, len(s.Endpoints))
				for _, e := range s.Endpoints {
					if e.AgentGUID == "" || seen[e.AgentGUID] {
						continue
					}
					seen[e.AgentGUID] = true
					rows = append(rows, []any{e.AgentGUID, e.Name, e.Type, e.OSName, e.OSPlatform, nonNil(e.IPs), e.Isolation, e.EPPStatus, e.EPPVersion,
						e.EPPComponent, e.EPPProducts, e.EPPPolicy, e.EPPLastConnected, e.EPPLastScanned, e.EDRConnectivity, e.EDRStatus, e.EDRLastConnected,
						mid(e.MachineID), e.Via})
				}
				if _, err := tx.CopyFrom(ctx, pgx.Identifier{"visionone_endpoints"}, []string{"agent_guid", "name", "type", "os_name", "os_platform", "ips",
					"isolation", "epp_status", "epp_version", "epp_component", "epp_products", "epp_policy", "epp_last_connected", "epp_last_scanned",
					"edr_connectivity", "edr_status", "edr_last_connected", "machine_id", "match_via"}, pgx.CopyFromRows(rows)); err != nil {
					return err
				}
				return nil
			})
		}
		if s.CVEs != nil {
			_ = section(&s.Status.CVEs, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `DELETE FROM visionone_device_cves`); err != nil {
					return err
				}
				rows := make([][]any, 0, len(s.CVEs))
				for _, c := range s.CVEs {
					lin, _ := json.Marshal(nonNilLinux(c.Linux))
					rows = append(rows, []any{c.DeviceID, c.DeviceName, c.CVE, c.CVSS, c.ExploitActivity, c.EventRisk, c.Status, c.ExploitAttempts, c.Published,
						nonNil(c.KBs), lin, mid(c.MachineID), c.Via})
				}
				if _, err := tx.CopyFrom(ctx, pgx.Identifier{"visionone_device_cves"}, []string{"device_id", "device_name", "cve_id", "cvss", "exploit_activity",
					"event_risk", "mitigation_status", "exploit_attempts", "published_at", "kbs", "linux", "machine_id", "match_via"}, pgx.CopyFromRows(rows)); err != nil {
					return err
				}
				return nil
			})
		}
		if s.Risk != nil {
			_ = section(&s.Status.Risk, func(tx pgx.Tx) error {
				if _, err := tx.Exec(ctx, `DELETE FROM visionone_risk`); err != nil {
					return err
				}
				seen := map[string]bool{}
				rows := make([][]any, 0, len(s.Risk))
				for _, r := range s.Risk {
					if r.DeviceID == "" || seen[r.DeviceID] {
						continue
					}
					seen[r.DeviceID] = true
					rows = append(rows, []any{r.DeviceID, r.DeviceName, r.OS, r.Score, mid(r.MachineID), r.Via})
				}
				if _, err := tx.CopyFrom(ctx, pgx.Identifier{"visionone_risk"}, []string{"device_id", "device_name", "os", "risk_score", "machine_id", "match_via"},
					pgx.CopyFromRows(rows)); err != nil {
					return err
				}
				return nil
			})
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		st, _ := json.Marshal(s.Status)
		_, err := tx.Exec(ctx, `UPDATE visionone_integration SET last_sync_at = $1, last_status = $2, sync_requested_at = NULL WHERE id = 1`,
			s.Status.Finished, st)
		return err
	})
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilLinux(s []visionone.LinuxRemediation) []visionone.LinuxRemediation {
	if s == nil {
		return []visionone.LinuxRemediation{}
	}
	return s
}

const v1EndpointCols = `agent_guid, name, type, os_name, os_platform, ips, isolation, epp_status, epp_version, epp_component, epp_products, epp_policy,
	epp_last_connected, epp_last_scanned, edr_connectivity, edr_status, edr_last_connected, coalesce(machine_id, ''), match_via`

func scanV1Endpoint(r pgx.CollectableRow) (visionone.EndpointRow, error) {
	var e visionone.EndpointRow
	err := r.Scan(&e.AgentGUID, &e.Name, &e.Type, &e.OSName, &e.OSPlatform, &e.IPs, &e.Isolation, &e.EPPStatus, &e.EPPVersion, &e.EPPComponent,
		&e.EPPProducts, &e.EPPPolicy, &e.EPPLastConnected, &e.EPPLastScanned, &e.EDRConnectivity, &e.EDRStatus, &e.EDRLastConnected, &e.MachineID, &e.Via)
	return e, err
}

// VisionOneEndpoints: todos os endpoints do último retrato, por nome.
func (p *Postgres) VisionOneEndpoints(ctx context.Context) ([]visionone.EndpointRow, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+v1EndpointCols+` FROM visionone_endpoints ORDER BY lower(name), agent_guid`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanV1Endpoint)
}

// VisionOneEndpointsOf: os endpoints ligados à máquina.
func (p *Postgres) VisionOneEndpointsOf(ctx context.Context, machineID string) ([]visionone.EndpointRow, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+v1EndpointCols+` FROM visionone_endpoints WHERE machine_id = $1 ORDER BY agent_guid`, machineID)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanV1Endpoint)
}

const v1CVECols = `device_id, device_name, cve_id, coalesce(cvss, 0)::float8, exploit_activity, event_risk, mitigation_status, exploit_attempts,
	published_at, kbs, linux, coalesce(machine_id, ''), match_via`

func scanV1CVE(r pgx.CollectableRow) (visionone.CVERow, error) {
	var c visionone.CVERow
	var lin []byte
	err := r.Scan(&c.DeviceID, &c.DeviceName, &c.CVE, &c.CVSS, &c.ExploitActivity, &c.EventRisk, &c.Status, &c.ExploitAttempts, &c.Published, &c.KBs,
		&lin, &c.MachineID, &c.Via)
	if err == nil {
		_ = json.Unmarshal(lin, &c.Linux)
	}
	return c, err
}

// exploitOrder: a ordem das CVEs: a exploração no mundo, as tentativas, o CVSS.
const exploitOrder = `CASE exploit_activity WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END DESC, exploit_attempts DESC, cvss DESC NULLS LAST, cve_id`

// VisionOneCVEsOf: as CVEs que o Vision One vê na máquina, as mais exploradas primeiro.
func (p *Postgres) VisionOneCVEsOf(ctx context.Context, machineID string, limit int) ([]visionone.CVERow, error) {
	rows, err := p.pool.Query(ctx, `SELECT `+v1CVECols+` FROM visionone_device_cves WHERE machine_id = $1 ORDER BY `+exploitOrder+` LIMIT $2`, machineID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, scanV1CVE)
}

// VisionOneCVESummary: uma CVE no parque: quantos dispositivos, quantos ligados ao patchd, o
// pior nível de exploração, as tentativas, o CVSS e as correções (KBs e pacotes).
type VisionOneCVESummary struct {
	CVE             string
	CVSS            float64
	ExploitActivity string
	ExploitAttempts int
	Devices         int
	Matched         int
	Open            int // os dispositivos com a mitigação ainda aberta (new, inProgress)
	KBs             []string
	Packages        []string
}

// VisionOneTopCVEs: as CVEs do parque, as mais exploradas primeiro.
func (p *Postgres) VisionOneTopCVEs(ctx context.Context, limit int) ([]VisionOneCVESummary, error) {
	rows, err := p.pool.Query(ctx, `SELECT cve_id, max(coalesce(cvss, 0))::float8,
			(array_agg(exploit_activity ORDER BY CASE exploit_activity WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END DESC))[1],
			sum(exploit_attempts)::int, count(*)::int, count(machine_id)::int,
			count(*) FILTER (WHERE mitigation_status IN ('new', 'inProgress'))::int,
			coalesce((SELECT array_agg(DISTINCT k ORDER BY k) FROM visionone_device_cves c2, unnest(c2.kbs) k WHERE c2.cve_id = c.cve_id), '{}'),
			coalesce((SELECT array_agg(DISTINCT l->>'packageName' ORDER BY l->>'packageName') FROM visionone_device_cves c3, jsonb_array_elements(c3.linux) l
				WHERE c3.cve_id = c.cve_id AND l->>'packageName' <> ''), '{}')
		FROM visionone_device_cves c GROUP BY cve_id
		ORDER BY max(CASE exploit_activity WHEN 'high' THEN 3 WHEN 'medium' THEN 2 WHEN 'low' THEN 1 ELSE 0 END) DESC, sum(exploit_attempts) DESC,
			count(*) DESC, max(coalesce(cvss, 0)) DESC, cve_id
		LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (VisionOneCVESummary, error) {
		var s VisionOneCVESummary
		err := r.Scan(&s.CVE, &s.CVSS, &s.ExploitActivity, &s.ExploitAttempts, &s.Devices, &s.Matched, &s.Open, &s.KBs, &s.Packages)
		return s, err
	})
}

// VisionOneCVETotals: as CVEs distintas, os pares dispositivo-CVE e os com exploração alta.
func (p *Postgres) VisionOneCVETotals(ctx context.Context) (cves, pairs, high int, err error) {
	err = p.pool.QueryRow(ctx, `SELECT count(DISTINCT cve_id)::int, count(*)::int, count(DISTINCT cve_id) FILTER (WHERE exploit_activity = 'high')::int
		FROM visionone_device_cves`).Scan(&cves, &pairs, &high)
	return cves, pairs, high, err
}

// VisionOneRisk: os dispositivos de maior risco.
func (p *Postgres) VisionOneRisk(ctx context.Context, limit int) ([]visionone.RiskRow, error) {
	rows, err := p.pool.Query(ctx, `SELECT device_id, device_name, os, risk_score, coalesce(machine_id, ''), match_via FROM visionone_risk
		ORDER BY risk_score DESC, lower(device_name), device_id LIMIT NULLIF($1, 0)`, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (visionone.RiskRow, error) {
		var x visionone.RiskRow
		err := r.Scan(&x.DeviceID, &x.DeviceName, &x.OS, &x.Score, &x.MachineID, &x.Via)
		return x, err
	})
}

// VisionOneDeviceFindings aggregates cached findings once for the operational
// device list. A canonical machine can have several Trend device IDs; count each
// vulnerability once. Unmatched ASRM identities remain separate.
type VisionOneDeviceFindings struct {
	MachineID, DeviceID, Name string
	CVEs, Open, High, Unknown int
	Attempts                  int64
}

func (p *Postgres) VisionOneDeviceFindings(ctx context.Context) ([]VisionOneDeviceFindings, error) {
	rows, err := p.pool.Query(ctx, `SELECT coalesce(machine_id,''),
		CASE WHEN machine_id IS NULL THEN device_id ELSE '' END, min(device_name),
		count(DISTINCT cve_id)::int,
		count(DISTINCT cve_id) FILTER (WHERE mitigation_status IN ('new','inProgress'))::int,
		count(DISTINCT cve_id) FILTER (WHERE mitigation_status IN ('new','inProgress') AND exploit_activity='high')::int,
		count(DISTINCT cve_id) FILTER (WHERE mitigation_status='')::int,
		sum(exploit_attempts)::bigint
		FROM visionone_device_cves GROUP BY machine_id, CASE WHEN machine_id IS NULL THEN device_id ELSE '' END`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (VisionOneDeviceFindings, error) {
		var x VisionOneDeviceFindings
		err := r.Scan(&x.MachineID, &x.DeviceID, &x.Name, &x.CVEs, &x.Open, &x.High, &x.Unknown, &x.Attempts)
		return x, err
	})
}

// VisionOneRiskOf: o maior risco entre os dispositivos ligados à máquina (ok = false: nenhum).
func (p *Postgres) VisionOneRiskOf(ctx context.Context, machineID string) (int, bool, error) {
	var score *int
	err := p.pool.QueryRow(ctx, `SELECT max(risk_score) FROM visionone_risk WHERE machine_id = $1`, machineID).Scan(&score)
	if err != nil || score == nil {
		return 0, false, err
	}
	return *score, true, nil
}
