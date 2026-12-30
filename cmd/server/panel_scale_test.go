package main

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/tasantiago/patchd/internal/api"
	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// queryCount conta as consultas ao banco: a página que faz uma por computador não aparece no tempo com o banco ao lado, e aparece aqui.
type queryCount struct {
	n    atomic.Int64
	mu   sync.Mutex
	seen map[string]int // nil: só conta
}

func (q *queryCount) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	q.n.Add(1)
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.seen != nil {
		q.seen[strings.Join(strings.Fields(d.SQL), " ")]++
	}
	return ctx
}
func (q *queryCount) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// TestPainelComOParqueInteiro: todas as páginas do painel com um parque cheio (PATCHD_TEST_PAINEL_N computadores, 3.500 se vazio) e meses de histórico: quanto
// cada uma leva, quantas consultas faz e o tamanho. É medida, e não conferência: só roda com PATCHD_TEST_PAINEL=<esquema>. O esquema fica no banco de teste, e a
// segunda rodada o aproveita. PATCHD_TEST_PAINEL_SO=<texto> mede só os caminhos com aquele texto, e mostra as consultas repetidas.
// PATCHD_TEST_PAINEL_NAVEGADOR=<script> não mede: abre o painel com esse parque num script do Node (endereço, sessão e o texto do _SO), para olhar as telas.
//
//	PATCHD_TEST_DATABASE_URL=... PATCHD_TEST_PAINEL=medida go test ./cmd/server -run TestPainelComOParqueInteiro -v -timeout 20m
func TestPainelComOParqueInteiro(t *testing.T) {
	ctx, _, pg, count, logger := scaleFleet(t)
	only := os.Getenv("PATCHD_TEST_PAINEL_SO")
	const session = panel.SessionPrefix + "sessao-de-medida-do-painel"
	now := time.Now().UTC()
	_ = pg.DeletePanelSession(ctx, identity.Hash(session))
	if err := pg.CreatePanelSession(ctx, identity.Hash(session), panel.Session{Username: "admin", Role: panel.RoleAdmin, Source: panel.SourceLocal, CreatedAt: now,
		ExpiresAt: now.Add(time.Hour), LastSeenAt: now}); err != nil {
		t.Fatal(err)
	}
	// Como no servidor (main.go): as avaliações quentes e os dois caches ligados.
	cs := newComplianceService(pg, logger)
	t0 := time.Now()
	if _, err := cs.Fleet(ctx); err != nil {
		t.Fatal(err)
	}
	t.Logf("avaliar o parque inteiro, na partida: %v", time.Since(t0).Round(time.Millisecond))
	_, jobKey, _ := jobs.GenerateKey()
	escrow, _ := machinebox.Generate()
	h := api.New(pg, logger, api.WithCompliance(cs), api.WithJobKey(jobKey), api.WithBIOSEscrow(escrow), api.WithListCache(api.DefaultListCacheTTL), api.WithLiveCache(api.DefaultLiveCacheTTL))
	if script := os.Getenv("PATCHD_TEST_PAINEL_NAVEGADOR"); script != "" {
		srv := httptest.NewServer(h)
		defer srv.Close()
		if b, err := exec.Command("node", script, srv.URL, session, only).CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		} else {
			t.Logf("%s", b)
		}
		return
	}
	type result struct {
		path         string
		cold, warm   time.Duration
		coldQ, warm2 int64
		kb, code     int
	}
	get := func(path string) (time.Duration, int64, int, int) {
		req := httptest.NewRequest("GET", path, nil)
		req.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: session})
		rec, before, start := httptest.NewRecorder(), count.n.Load(), time.Now()
		h.ServeHTTP(rec, req)
		return time.Since(start), count.n.Load() - before, rec.Body.Len() / 1024, rec.Code
	}
	var out []result
	for _, p := range panelPages(t) {
		if !strings.Contains(p, only) {
			continue
		}
		if only != "" {
			count.mu.Lock()
			count.seen = map[string]int{}
			count.mu.Unlock()
		}
		r := result{path: p}
		r.cold, r.coldQ, r.kb, r.code = get(p)
		if only != "" {
			count.mu.Lock()
			for q, times := range count.seen {
				t.Logf("    %3dx %.220s", times, q)
			}
			count.seen = nil
			count.mu.Unlock()
		}
		r.warm, r.warm2, _, _ = get(p)
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b result) int { return cmp.Compare(b.warm, a.warm) })
	for _, r := range out {
		t.Logf("%-58s %3d  1a %6d ms %4d cons.  2a %6d ms %4d cons. %6d KB", r.path, r.code, r.cold.Milliseconds(), r.coldQ, r.warm.Milliseconds(), r.warm2, r.kb)
	}
}

// scaleFleet abre o parque de medida, e o monta na primeira vez.
func scaleFleet(t *testing.T) (context.Context, *pgxpool.Pool, *store.Postgres, *queryCount, *slog.Logger) {
	t.Helper()
	schema := os.Getenv("PATCHD_TEST_PAINEL")
	url := os.Getenv("PATCHD_TEST_DATABASE_URL")
	if url == "" || !regexp.MustCompile(`^[a-z][a-z0-9_]{0,30}$`).MatchString(schema) {
		t.Skip("PATCHD_TEST_PAINEL (o nome do esquema) e PATCHD_TEST_DATABASE_URL não definidos")
	}
	n := 3500
	if v, err := strconv.Atoi(os.Getenv("PATCHD_TEST_PAINEL_N")); err == nil && v > 0 {
		n = v
	}
	ctx := context.Background()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	count := &queryCount{}
	cfg.ConnConfig.RuntimeParams["search_path"], cfg.ConnConfig.RuntimeParams["jit"] = schema, "off" // o jit como em store.Connect
	cfg.ConnConfig.Tracer, cfg.MaxConns = count, 10
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, "CREATE SCHEMA IF NOT EXISTS "+schema); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	if err := store.Migrate(ctx, pool, logger); err != nil {
		t.Fatal(err)
	}
	pg := store.NewPostgres(pool)
	var have int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM machines`).Scan(&have); err != nil {
		t.Fatal(err)
	}
	if have == 0 {
		t0 := time.Now()
		fillFleet(t, ctx, pool, pg, n)
		t.Logf("parque de %d computadores montado em %v", n, time.Since(t0).Round(time.Second))
	}
	return ctx, pool, pg, count, logger
}

// TestCheckinComOParqueInteiro: cada computador do parque de medida faz um check-in com estado, segurança e 60 minutos de amostras, 32 ao mesmo tempo. Também é
// medida: o tempo no meio e no pior 1%, e as consultas de cada check-in.
//
//	PATCHD_TEST_DATABASE_URL=... PATCHD_TEST_PAINEL=medida go test ./cmd/server -run TestCheckinComOParqueInteiro -v
func TestCheckinComOParqueInteiro(t *testing.T) {
	ctx, pool, pg, count, logger := scaleFleet(t)
	rows, err := pool.Query(ctx, `SELECT id FROM machines ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	// A credencial de cada um é a mesma palavra com o ID: só o servidor de mentira a aceita.
	secret := func(id string) string { return identity.CredentialPrefix + strings.Repeat("m", 24) + id }
	hashes := make([][]byte, len(ids))
	for i, id := range ids {
		hashes[i] = identity.Hash(secret(id))
	}
	if _, err := pool.Exec(ctx, `UPDATE machines m SET credential_hash = x.h FROM unnest($1::text[], $2::bytea[]) x(id, h) WHERE m.id = x.id`, ids, hashes); err != nil {
		t.Fatal(err)
	}
	_, jobKey, _ := jobs.GenerateKey()
	cs := newComplianceService(pg, logger)
	if _, err := cs.Fleet(ctx); err != nil { // como no servidor, que já avaliou o parque
		t.Fatal(err)
	}
	h := api.New(pg, logger, api.WithCompliance(cs), api.WithJobKey(jobKey))
	now, yes := time.Now().UTC().Truncate(time.Minute), true
	body := func(i int, id string) []byte {
		req := protocol.CheckinRequest{AgentVersion: "v0.18.100", SentAt: now, Capabilities: []string{protocol.CapabilityJobs, protocol.CapabilityStandardization, protocol.CapabilityShield,
			protocol.CapabilityDiagnose, protocol.CapabilityQuickFix, protocol.CapabilityIsolate, protocol.CapabilityScreen, protocol.CapabilityWinCache},
			State: &protocol.MachineState{CollectedAt: now, Interfaces: []protocol.NetInterface{{Name: "Ethernet", MAC: fmt.Sprintf("00:1b:21:00:%02x:%02x", i>>8, i&255), IPv4: []string{fmt.Sprintf("10.%d.%d.%d/23", i%20, i>>8, i&255)}, Up: true}},
				Disks:   []protocol.Disk{{Mount: "C:", FS: "NTFS", Model: "Disco de exemplo", Bus: "NVMe", TotalBytes: 512e9, FreeBytes: 200e9}},
				Users:   []protocol.LoggedUser{{Account: fmt.Sprintf(`EXEMPLO\pessoa.%04d`, i), DisplayName: fmt.Sprintf("Pessoa %04d", i), Session: protocol.SessionConsole, Active: true}},
				Posture: &protocol.Posture{CollectedAt: now, AVKnown: true, AdminsKnown: true, Firewall: &protocol.PostureFirewall{Name: "Firewall", Enabled: &yes}}}}
		for m := range 60 {
			req.Perf = append(req.Perf, protocol.PerfSample{At: now.Add(-time.Duration(60-m) * time.Minute), CPU: float64(10 + (i+m)%30), Mem: 40, Disks: map[string]float64{"C:": 39}})
		}
		b, err := json.Marshal(req)
		if err != nil {
			t.Error(err)
		}
		return b
	}
	for _, round := range []string{"primeira volta", "segunda volta"} {
		took, codes := make([]time.Duration, len(ids)), sync.Map{}
		count.mu.Lock()
		count.seen = map[string]int{}
		count.mu.Unlock()
		q0, start, next := count.n.Load(), time.Now(), atomic.Int64{}
		var wg sync.WaitGroup
		for range 32 {
			wg.Go(func() {
				for i := int(next.Add(1)) - 1; i < len(ids); i = int(next.Add(1)) - 1 {
					req := httptest.NewRequest("POST", "/api/v1/agent/checkin", bytes.NewReader(body(i, ids[i])))
					req.Header.Set("Authorization", "Bearer "+secret(ids[i]))
					req.Header.Set("Content-Type", "application/json")
					rec, t0 := httptest.NewRecorder(), time.Now()
					h.ServeHTTP(rec, req)
					took[i] = time.Since(t0)
					codes.Store(rec.Code, rec.Body.String())
				}
			})
		}
		wg.Wait()
		all := time.Since(start)
		slices.Sort(took)
		t.Logf("%s: %d check-ins em %v (%.0f por segundo); metade em até %v, 99%% em até %v; %.1f consultas cada", round, len(ids), all.Round(time.Millisecond), float64(len(ids))/all.Seconds(),
			took[len(took)/2].Round(time.Millisecond), took[len(took)*99/100].Round(time.Millisecond), float64(count.n.Load()-q0)/float64(len(ids)))
		codes.Range(func(code, reply any) bool {
			if t.Logf("    resposta %v", code); code != http.StatusOK {
				t.Errorf("    %.200s", reply)
			}
			return true
		})
		count.mu.Lock()
		for q, times := range count.seen {
			if times >= len(ids)/10 {
				t.Logf("    %.1f por check-in: %.200s", float64(times)/float64(len(ids)), q)
			}
		}
		count.seen = nil
		count.mu.Unlock()
	}
}

// panelPages: as páginas do painel, lidas da tabela de rotas para nenhuma nova ficar de fora. {id} é um computador; as de outro número usam 1.
func panelPages(t *testing.T) []string {
	src, err := os.ReadFile("../../internal/api/api.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, m := range regexp.MustCompile(`"GET (/painel[^"]*)"`).FindAllStringSubmatch(string(src), -1) {
		p := strings.ReplaceAll(m[1], "{$}", "")
		if strings.HasSuffix(p, "/entrar") || strings.HasSuffix(p, "/retorno") || strings.Contains(p, "{sessao}") {
			continue
		}
		if strings.Contains(p, "/maquinas/") || strings.Contains(p, "/desaparecidos/") {
			p = strings.ReplaceAll(p, "{id}", "pc-0007")
		}
		if out = append(out, regexp.MustCompile(`\{[a-z]+\}`).ReplaceAllString(p, "1")); p == "/painel/maquinas/pc-0007" {
			for _, tab := range []string{"hardware", "software", "pendencias", "desempenho", "seguranca", "bios", "tempo", "diagnostico", "terminal"} {
				out = append(out, p+"?aba="+tab)
			}
		}
	}
	return append(out, "/painel/parque?q=sala", "/painel/buscar?q=ana", "/painel/pessoas/ver?conta=EXEMPLO%5Cpessoa.0007", "/painel/patch?aba=geral", "/painel/patch?aba=terceiros",
		"/painel/jobs?aba=tarefas", "/painel/configuracao?aba=auditoria", "/painel/configuracao?aba=saude", "/painel/configuracao?aba=agente", "/painel/configuracao?aba=parametros", "/painel/configuracao?aba=localizacoes", "/painel/shield?aba=ranking", "/painel/shield?aba=equipamentos", "/painel/inventario/programa?so=windows&nome=programa+aadx&fab=Fabricante+03", "/painel/inventario/sem-agente?ver=recuperacao")
}

// fillFleet enche o banco: 85% Windows, 10% Linux e 5% Mac, com inventário, busca, estado e segurança de cada um, e o histórico que o servidor guarda.
func fillFleet(t *testing.T, ctx context.Context, pool *pgxpool.Pool, pg *store.Postgres, n int) {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Second)
	yes, no, lock := true, false, 900
	one := func(i int) error {
		id, name := fmt.Sprintf("pc-%04d", i), fmt.Sprintf("PC-%05d", 41000+i)
		inv := protocol.InventoryReport{SchemaVersion: 1, AgentVersion: "v0.18.100", CollectedAt: now, OS: protocol.OSInfo{Arch: "amd64", Hostname: name, Sources: []string{"teste"}}}
		scan := protocol.PatchScanReport{SchemaVersion: 2, AgentVersion: "v0.18.100", ScannedAt: now, Reboot: &protocol.RebootStatus{Pending: &no, LastBoot: ptrTime(now.Add(-time.Duration(i%30) * 24 * time.Hour))}}
		if i%6 == 0 {
			scan.Reboot.Pending = &yes
		}
		state := protocol.MachineState{CollectedAt: now, Interfaces: []protocol.NetInterface{{Name: "Ethernet", MAC: fmt.Sprintf("00:1b:21:00:%02x:%02x", i>>8, i&255), IPv4: []string{fmt.Sprintf("10.%d.%d.%d/23", i%20, i>>8, i&255)}, Up: true}},
			Disks: []protocol.Disk{{Mount: "C:", FS: "NTFS", Model: "Disco de exemplo", Bus: "NVMe", TotalBytes: 512e9, FreeBytes: uint64(5e9 + i%400*1e9)}},
			Users: []protocol.LoggedUser{{Account: fmt.Sprintf(`EXEMPLO\pessoa.%04d`, i), DisplayName: fmt.Sprintf("Pessoa %04d", i), Session: protocol.SessionConsole, Active: i%3 > 0}}}
		post := protocol.Posture{CollectedAt: now, AVKnown: true, AdminsKnown: true, Volumes: []protocol.PostureVolume{{Mount: "C:", System: true, Encrypted: pick(i%4 > 0, &yes, &no)}},
			Firewall: &protocol.PostureFirewall{Name: "Firewall", Enabled: &yes}, Antivirus: []protocol.PostureAV{{Name: "Antivírus de exemplo", Active: &yes, Updated: pick(i%9 > 0, &yes, &no)}},
			Admins: []protocol.PostureAdmin{{Name: "EXEMPLO\\Admins", Group: true}, {Name: "Administrador", Builtin: true, Local: true}}, RDP: pick(i%5 == 0, &yes, &no), LockSecs: &lock}
		programs, prefix := 110, "Programa "
		switch {
		case i%20 == 1:
			inv.OS.Family, inv.OS.ID, inv.OS.Name, inv.OS.Version, inv.OS.Build = "darwin", "macos", "macOS", "26.5.2", "25F84"
			inv.Hardware = &protocol.Hardware{Manufacturer: "Apple", Model: "Mac15,12", SerialNumber: "SN" + strconv.Itoa(41000+i), MemoryBytes: 16 << 30}
			state.Mac = &protocol.MacState{}
		case i%10 == 2:
			inv.OS.Family, inv.OS.ID, inv.OS.Name, inv.OS.Version, inv.OS.Kernel = "linux", "ubuntu", "Ubuntu", "24.04", "6.8.0-60-generic"
			programs, prefix = 1800, "pacote-"
		default:
			inv.OS.Family, inv.OS.ID, inv.OS.Name, inv.OS.Edition, inv.OS.Version, inv.OS.Build = "windows", "windows", "Windows 11 Pro", "Professional", "25H2", fmt.Sprintf("26200.%d", 7000+i%12*100)
			for k := range 4 + i%3 {
				scan.Scans = scanAdd(scan.Scans, protocol.MissingUpdate{ID: fmt.Sprintf("00000000-0000-0000-0000-%012d", k), Revision: 1, KBs: []string{strconv.Itoa(5129195 + k)}, Title: fmt.Sprintf("2026-12 Atualização de exemplo %d (KB%d)", k, 5129195+k),
					Classification: pick(k%2 == 0, "security", "update"), Severity: "Critical", Type: "software", ReleasedAt: "2026-12-09", Source: "wua"})
			}
		}
		if inv.Hardware == nil {
			settings := make([]protocol.BIOSSetting, 0, 150)
			for k := range 150 {
				settings = append(settings, protocol.BIOSSetting{Name: fmt.Sprintf("Ajuste de exemplo %03d", k), Path: `\Advanced`, Kind: protocol.BIOSKindEnum, Value: pick((i+k)%17 == 0, "Disable", "Enable"), Possible: []string{"Disable", "Enable"}})
			}
			inv.Hardware = &protocol.Hardware{Manufacturer: "HP", Model: fmt.Sprintf("Modelo de exemplo %02d", i%25), SerialNumber: "SN" + strconv.Itoa(41000+i), ChassisType: pick(i%3 == 0, "10", "3"), BIOSVersion: fmt.Sprintf("S01 Ver. 02.%02d.00", i%9), BIOSDate: "2025-08-01",
				CPUModel: "Processador de exemplo", CPUThreads: 12, MemoryBytes: uint64(8+i%3*8) << 30, Firmware: &protocol.Firmware{Mode: protocol.FirmwareUEFI, SecureBoot: &yes, TPM: "2.0", SecureBootCerts: "2011", Interface: protocol.FirmwareHP,
					AdminPassword: pick(i%2 == 0, &yes, &no), Settings: settings, Boot: &protocol.BootConfig{Current: "0001", Entries: []protocol.BootEntry{{ID: "0003", Name: "USB", Kind: protocol.BootUSB}, {ID: "0001", Name: "Windows Boot Manager", Kind: protocol.BootDisk}}}}}
		}
		for k := range programs {
			inv.Software = append(inv.Software, protocol.Software{Name: prefix + letters((k+i%7*5)%(programs+40)), Version: fmt.Sprintf("1.%d.%d", k%9, i%5), Publisher: fmt.Sprintf("Fabricante %02d", k%30), Scope: "machine", Source: "registry"})
		}
		if i%10 == 0 { // o mesmo programa duas vezes
			inv.Software = append(inv.Software, protocol.Software{Name: inv.Software[5].Name, Version: "0.9", Publisher: inv.Software[5].Publisher, Scope: "machine", Source: "registry"})
		}
		if scan.Scans == nil {
			scan.Scans = []protocol.ScanResult{{Source: "wua", Missing: []protocol.MissingUpdate{}}}
		}
		inv.Hash, _ = inv.ContentHash()
		post.OS = inv.OS.Family
		if _, err := pg.SaveInventory(ctx, id, inv); err != nil {
			return err
		}
		if err := pg.SaveScan(ctx, id, scan); err != nil {
			return err
		}
		if err := pg.SaveHostState(ctx, id, &state, fmt.Sprintf("10.%d.%d.%d", i%20, i>>8, i&255)); err != nil {
			return err
		}
		known := map[string]posture.Known{}
		for _, r := range posture.Evaluate(post, posture.Machine{OS: post.OS}, posture.Policy{}) {
			known[r.Check.ID] = posture.Known{Level: r.Level}
		}
		return pg.SavePosture(ctx, store.MachinePosture{MachineID: id, Data: post, Known: known, ChangedAt: now, SeenAt: now}, nil)
	}
	var wg sync.WaitGroup
	errs := make([]error, 4)
	for w := range errs {
		wg.Go(func() {
			for i := w; i < n && errs[w] == nil; i += len(errs) {
				errs[w] = one(i)
			}
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var assets []store.AssetLocation
	for i := range n + 500 {
		assets = append(assets, store.AssetLocation{Tombo: strconv.Itoa(41000 + i), Building: fmt.Sprintf("PREDIO %02d", i%40), Room: fmt.Sprintf("SALA %03d", i%300), Unit: fmt.Sprintf("SETOR %03d", i%150)})
	}
	if err := pg.ReplaceAssetLocations(ctx, assets, store.AssetImport{By: "t", File: "p.csv"}); err != nil {
		t.Fatal(err)
	}
	for _, q := range fleetHistory {
		t0 := time.Now()
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%v\n%s", err, q)
		}
		t.Logf("  %6d ms %.70s", time.Since(t0).Milliseconds(), strings.Join(strings.Fields(q), " "))
	}
}

// fleetHistory: o que se acumula, no tamanho que a guarda do servidor deixa.
var fleetHistory = []string{
	`UPDATE machines SET agent_version = 'v0.18.100', enrolled_at = now() - interval '200 days', first_seen_at = now() - interval '200 days', last_seen_at = now() - (abs(hashtext(id)) % 100) * interval '1 minute' WHERE true`,
	`UPDATE machines SET last_seen_at = now() - (abs(hashtext(id)) % 60) * interval '1 day' WHERE abs(hashtext(id)) % 12 = 0`,
	`INSERT INTO machine_people (machine_id, account, name, days, first_day, last_day)
	 SELECT id, 'EXEMPLO\pessoa.' || lpad(((right(id, 4)::int + k * 11) % 3500)::text, 4, '0'), 'Pessoa ' || ((right(id, 4)::int + k * 11) % 3500), 60 - k * 9, current_date - 120, current_date - k FROM machines, generate_series(0, 4) k`,
	`INSERT INTO perf_hourly (machine_id, hour, cpu_avg, cpu_max, mem_avg, mem_max, disk_min, samples)
	 SELECT id, date_trunc('hour', now()) - h * interval '1 hour', 20 + h % 30, 60 + h % 40, 50 + h % 20, 70 + h % 25, 40, 12 FROM machines, generate_series(2, 2160) h WHERE h % 24 BETWEEN 0 AND 9`,
	`INSERT INTO perf_samples (machine_id, at, cpu, mem, disks) SELECT id, date_trunc('minute', now()) - m * interval '5 minutes', 10 + (m + abs(hashtext(id))) % 80, 40 + m % 50, '{"C:": 40}' FROM machines, generate_series(0, 200) m`,
	`INSERT INTO perf_alerts (machine_id, metric, target, opened_at, closed_at, open_value, peak, last_value)
	 SELECT id, (ARRAY['cpu','mem','disk'])[1 + k % 3], CASE WHEN k % 3 = 2 THEN 'C:' ELSE '' END, now() - k * interval '4 days', CASE WHEN k > 0 OR abs(hashtext(id)) % 9 > 0 THEN now() - k * interval '4 days' + interval '1 hour' END, 95, 99, 90 FROM machines, generate_series(0, 9) k`,
	`INSERT INTO jobs (machine_id, type, state, payload, signature, created_by, created_at, not_after, delivered_at, finished_at, detail)
	 SELECT id, (ARRAY['windows_update','rescan','reboot','thirdparty','diagnostico'])[1 + k % 5], (ARRAY['concluido','concluido','concluido','falhou','expirado'])[1 + (k + abs(hashtext(id))) % 5], '{}', 'x', 'ana.souza',
	        now() - k * interval '3 days', now() - k * interval '3 days' + interval '1 day', now() - k * interval '3 days', now() - k * interval '3 days' + interval '9 minutes', 'resultado de exemplo' FROM machines, generate_series(1, 40) k`,
	`INSERT INTO audit_events (at, username, source, action, target, detail, remote) SELECT now() - k * interval '2 minutes', 'pessoa' || k % 30, 'local', (ARRAY['login','job.criar','campanha.criar','maquina.anotar'])[1 + k % 4], 'pc-' || lpad((k % 3500)::text, 4, '0'), 'detalhe de exemplo', '192.0.2.10' FROM generate_series(1, 200000) k`,
	`INSERT INTO machine_posture_events (machine_id, at, check_id, from_level, to_level, worse, detail) SELECT id, now() - k * interval '9 days', 'av', 'ok', 'bad', k % 2 = 0, 'exemplo' FROM machines, generate_series(1, 20) k`,
	`INSERT INTO agent_recoveries (machine_id, since, problem, tries, fixed_at, ours, reported_at) SELECT id, now() - k * interval '3 days', 'parado', 1, now() - k * interval '3 days' + interval '6 minutes', true, now() - k * interval '3 days' FROM machines, generate_series(1, 5) k WHERE abs(hashtext(id)) % 4 = 0`,
	`INSERT INTO bios_changes (machine_id, at, name, from_value, to_value, weaker, cause) SELECT id, now() - k * interval '9 days', 'Ajuste de exemplo 001', 'Enable', 'Disable', k % 2 = 0, 'por_fora' FROM machines, generate_series(1, 6) k`,
	`INSERT INTO shield_scores (machine_id, score, sealed, overall, details, evaluated_at, changed_at) SELECT id, 60 + abs(hashtext(id)) % 40, abs(hashtext(id)) % 3 = 0, 'ok', '{}', now(), now() FROM machines`,
	`INSERT INTO shield_daily (machine_id, day, score, sealed, user_fault, no_data) SELECT id, current_date - k, 80, true, false, false FROM machines, generate_series(0, 89) k`,
	`INSERT INTO discovery_hosts (ip, first_seen_at, last_seen_at, ports, hostname, os_guess) SELECT '10.30.0.0'::inet + k, now() - interval '30 days', now(), '445,135', 'EQUIP-' || k, 'windows' FROM generate_series(1, 4000) k`,
	`INSERT INTO machine_notes (machine_id, created_at, created_by, body) SELECT id, now() - k * interval '20 days', 'ana.souza', 'Anotação de exemplo' FROM machines, generate_series(1, 3) k`,
	`INSERT INTO usb_devices (machine_id, name, serial, bytes, first_at, last_at) SELECT id, 'Pen drive de exemplo', 'S' || k, 32000000000, now() - interval '60 days', now() - k * interval '5 days' FROM machines, generate_series(1, 3) k`,
	`INSERT INTO server_health_hourly (hour, samples, cpu_avg, cpu_max, mem_avg, mem_max, mem_bytes_max, requests, slow, errors, lat_avg_ms, lat_p95_max_ms, pool_in_use, pool_max, pool_waits, db_bytes, goroutines)
	 SELECT date_trunc('hour', now()) - k * interval '1 hour', 60, 10, 30, 20, 40, 500000000, 40000, 3, 0, 8, 40, 4, 20, 0, 9000000000, 400 FROM generate_series(1, 2160) k`,
	`ANALYZE`,
}

// letters: um nome só de letras para cada número (o painel tira os números do nome para achar os duplicados).
func letters(k int) string {
	return string([]byte{byte('A' + k/676), byte('a' + k/26%26), byte('a' + k%26)}) + "x"
}

func ptrTime(t time.Time) *time.Time { return &t }

func pick[T any](ok bool, a, b T) T {
	if ok {
		return a
	}
	return b
}

func scanAdd(l []protocol.ScanResult, u protocol.MissingUpdate) []protocol.ScanResult {
	if len(l) == 0 {
		l = []protocol.ScanResult{{Source: "wua"}}
	}
	l[0].Missing = append(l[0].Missing, u)
	return l
}
