package store

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/integrations/visionone"
)

// O retrato do Vision One: a configuração (o token selado fica; nil não apaga), a troca das
// seções que deram certo (a que falhou fica como estava), o vínculo com máquina que sumiu
// vira vazio, e as consultas do painel.
func TestVisionOneRetrato(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	for _, id := range []string{"m1", "m2"} {
		if _, err := pool.Exec(ctx, `INSERT INTO machines (id) VALUES ($1)`, id); err != nil {
			t.Fatal(err)
		}
	}
	if c, err := st.VisionOneConfig(ctx); err != nil || c.Enabled || c.HasToken || c.Region != "us" {
		t.Fatalf("padrão: %+v %v", c, err)
	}
	if err := st.RequestVisionOneSync(ctx); err == nil {
		t.Error("pedido sem configuração")
	}
	if err := st.SaveVisionOneConfig(ctx, true, "eu", 6, []byte("selado"), "ana"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveVisionOneConfig(ctx, true, "eu", 12, nil, "rui"); err != nil {
		t.Fatal(err)
	}
	if err := st.SaveVisionOneConfig(ctx, true, "marte", 12, nil, "rui"); err == nil {
		t.Error("região inválida aceita")
	}
	c, _ := st.VisionOneConfig(ctx)
	if !c.HasToken || string(c.SealedToken) != "selado" || c.IntervalHours != 12 || c.UpdatedBy != "rui" {
		t.Fatalf("config: %+v", c)
	}
	if err := st.RequestVisionOneSync(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	pub := now.AddDate(-1, 0, 0)
	res := visionone.SyncResult{Status: visionone.Status{Started: now, Finished: now, Endpoints: visionone.Section{OK: true, Count: 2}},
		Endpoints: []visionone.EndpointRow{
			{AgentGUID: "g1", Name: "EQ1001", IPs: []string{"10.0.0.1"}, EPPStatus: "on", EPPComponent: "outdatedVersion", MachineID: "m1", Via: visionone.ViaName},
			{AgentGUID: "g2", Name: "SUMIU", MachineID: "nao-existe", Via: visionone.ViaIP},
			{AgentGUID: "g1", Name: "repetido"}},
		CVEs: []visionone.CVERow{
			{DeviceID: "d1", DeviceName: "EQ1001", CVE: "CVE-2026-0001", CVSS: 9.8, ExploitActivity: "high", Status: "new", ExploitAttempts: 3, Published: &pub,
				KBs: []string{"KB5050001"}, MachineID: "m1", Via: visionone.ViaName},
			{DeviceID: "d2", DeviceName: "SRV", CVE: "CVE-2026-0001", CVSS: 9.8, ExploitActivity: "high", Status: "mitigated",
				Linux: []visionone.LinuxRemediation{{Package: "openssl", MinVersion: "3.0.13"}}},
			{DeviceID: "d1", DeviceName: "EQ1001", CVE: "CVE-2025-0002", CVSS: 5, ExploitActivity: "low", MachineID: "m1"}},
		Risk: []visionone.RiskRow{{DeviceID: "d1", DeviceName: "EQ1001", Score: 84, MachineID: "m1"}, {DeviceID: "d3", DeviceName: "X", Score: 30}}}
	if err := st.SaveVisionOneSync(ctx, res); err != nil {
		t.Fatal(err)
	}
	c, _ = st.VisionOneConfig(ctx)
	if c.SyncRequested != nil || c.LastSync == nil || !c.Status.Endpoints.OK {
		t.Fatalf("depois da sincronização: %+v", c)
	}
	eps, _ := st.VisionOneEndpoints(ctx)
	if len(eps) != 2 || eps[0].Name != "EQ1001" || eps[0].MachineID != "m1" || eps[1].MachineID != "" || eps[0].EPPComponent != "outdatedVersion" {
		t.Fatalf("endpoints: %+v", eps)
	}
	if got, _ := st.VisionOneEndpointsOf(ctx, "m1"); len(got) != 1 {
		t.Fatalf("da máquina: %+v", got)
	}
	cves, _ := st.VisionOneCVEsOf(ctx, "m1", 10)
	if len(cves) != 2 || cves[0].CVE != "CVE-2026-0001" || cves[0].KBs[0] != "KB5050001" || cves[0].Published == nil {
		t.Fatalf("CVEs da máquina: %+v", cves)
	}
	top, err := st.VisionOneTopCVEs(ctx, 10)
	if err != nil || len(top) != 2 || top[0].CVE != "CVE-2026-0001" || top[0].Devices != 2 || top[0].Matched != 1 || top[0].Open != 1 ||
		len(top[0].KBs) != 1 || len(top[0].Packages) != 1 || top[0].Packages[0] != "openssl" || top[0].ExploitActivity != "high" {
		t.Fatalf("top: %+v %v", top, err)
	}
	if n, pairs, high, err := st.VisionOneCVETotals(ctx); err != nil || n != 2 || pairs != 3 || high != 1 {
		t.Fatalf("totais: %d %d %d %v", n, pairs, high, err)
	}
	if score, ok, _ := st.VisionOneRiskOf(ctx, "m1"); !ok || score != 84 {
		t.Fatalf("risco: %d %v", score, ok)
	}
	if r, _ := st.VisionOneRisk(ctx, 10); len(r) != 2 || r[0].Score != 84 {
		t.Fatalf("risco do parque: %+v", r)
	}
	// Só os endpoints deram certo agora: as CVEs e o risco ficam como estavam.
	res2 := visionone.SyncResult{Status: visionone.Status{Started: now, Finished: now.Add(time.Hour)}, Endpoints: []visionone.EndpointRow{}}
	if err := st.SaveVisionOneSync(ctx, res2); err != nil {
		t.Fatal(err)
	}
	if eps, _ := st.VisionOneEndpoints(ctx); len(eps) != 0 {
		t.Fatalf("endpoints trocados por vazio: %+v", eps)
	}
	if n, _, _, _ := st.VisionOneCVETotals(ctx); n != 2 {
		t.Fatal("as CVEs sumiram com a seção que falhou")
	}
	// Um identificador que não é CVE (de fabricante) grava; um que o banco recusa derruba só a
	// seção dele (com o motivo no estado): os endpoints da mesma sincronização ficam.
	res3 := visionone.SyncResult{Status: visionone.Status{Started: now, Finished: now.Add(2 * time.Hour),
		Endpoints: visionone.Section{OK: true, Count: 1}, CVEs: visionone.Section{OK: true, Count: 2}},
		Endpoints: []visionone.EndpointRow{{AgentGUID: "g7", Name: "NOVO"}},
		CVEs:      []visionone.CVERow{{DeviceID: "d1", DeviceName: "EQ1001", CVE: "ZDI-26-001"}, {DeviceID: "d1", DeviceName: "EQ1001", CVE: "com espaço"}}}
	if err := st.SaveVisionOneSync(ctx, res3); err != nil {
		t.Fatal(err)
	}
	c, _ = st.VisionOneConfig(ctx)
	if eps, _ := st.VisionOneEndpoints(ctx); len(eps) != 1 || eps[0].Name != "NOVO" || !c.Status.Endpoints.OK || c.Status.CVEs.OK ||
		!strings.Contains(c.Status.CVEs.Error, "não gravada") {
		t.Fatalf("seção recusada: %+v %+v", eps, c.Status)
	}
	if n, _, _, _ := st.VisionOneCVETotals(ctx); n != 2 {
		t.Fatal("as CVEs anteriores sumiram com a seção recusada")
	}
	res3.CVEs = res3.CVEs[:1]
	if err := st.SaveVisionOneSync(ctx, res3); err != nil {
		t.Fatal(err)
	}
	if top, _ := st.VisionOneTopCVEs(ctx, 10); len(top) != 1 || top[0].CVE != "ZDI-26-001" {
		t.Fatalf("identificador de fabricante: %+v", top)
	}
	if err := st.ClearVisionOneToken(ctx, "ana"); err != nil {
		t.Fatal(err)
	}
	if c, _ := st.VisionOneConfig(ctx); c.HasToken || c.Enabled {
		t.Fatalf("token apagado: %+v", c)
	}
}

func TestVisionOneOperationalAggregates(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	for _, sql := range []string{
		`INSERT INTO machines(id) VALUES('m1')`,
		`INSERT INTO visionone_device_cves(device_id,device_name,cve_id,mitigation_status,exploit_activity,exploit_attempts,machine_id) VALUES
		('d1','A','CVE-2026-0001','new','high',3,'m1'),('d2','A','CVE-2026-0001','inProgress','high',4,'m1'),
		('d1','A','CVE-2026-0002','','high',0,'m1'),('d2','A','CVE-2026-0003','closed','high',0,'m1'),
		('outside','A','CVE-2026-0001','new','high',1,NULL)`,
		`INSERT INTO visionone_risk(device_id,device_name,risk_score) SELECT 'risk-'||n,'name-'||n,n FROM generate_series(1,35) n`,
	} {
		if _, err := pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := st.VisionOneDeviceFindings(ctx)
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	for _, r := range rows {
		if r.MachineID == "m1" && (r.CVEs != 3 || r.Open != 1 || r.High != 1 || r.Unknown != 1 || r.Attempts != 7) {
			t.Fatalf("duplicate/unknown findings counted incorrectly: %+v", r)
		}
	}
	all, err := st.VisionOneRisk(ctx, 0)
	if err != nil || len(all) != 35 || all[0].Score != 35 {
		t.Fatal(all, err)
	}
	limited, err := st.VisionOneRisk(ctx, 20)
	if err != nil || len(limited) != 20 {
		t.Fatal(limited, err)
	}
	top, err := st.VisionOneTopCVEs(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range top {
		if r.CVE == "CVE-2026-0002" && r.Open != 0 {
			t.Fatal("unknown mitigation counted as open", r)
		}
	}
}
