package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/integrations/visionone"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/panel"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/store"
)

// O Vision One de ponta a ponta, contra uma API simulada: o admin grava a região e o token
// (selado: não volta na página nem na auditoria), testa e pede a sincronização; a página
// mostra os indicadores e as CVEs, e a página da máquina, o cartão. A leitura não muda nada.
func TestVisionOneNoPainel(t *testing.T) {
	st, pool := shieldPG(t)
	ctx := context.Background()
	agora := time.Now().UTC()
	for _, m := range []struct{ id, host, ip string }{{"m1", "EQ1001", "10.0.0.1"}, {"m2", "EQ1002", "10.0.0.2"}} {
		var inv int64
		if _, err := pool.Exec(ctx, `INSERT INTO machines (id, ring, last_seen_at, last_checkin_addr) VALUES ($1, 1, $2, $3::inet)`, m.id, agora, m.ip); err != nil {
			t.Fatal(err)
		}
		if err := pool.QueryRow(ctx, `INSERT INTO inventory_reports (machine_id, hash, schema_version, collected_at, hostname, report) VALUES ($1, 'h', 1, $2, $3, '{}') RETURNING id`,
			m.id, agora, m.host).Scan(&inv); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `UPDATE machines SET current_inventory_id = $2 WHERE id = $1`, m.id, inv); err != nil {
			t.Fatal(err)
		}
	}
	const admin, leitor = panel.SessionPrefix + "v1-admin", panel.SessionPrefix + "v1-leitor"
	for cookie, role := range map[string]string{admin: panel.RoleAdmin, leitor: panel.RoleRead} {
		if err := st.CreatePanelSession(ctx, identity.Hash(cookie), panel.Session{Username: "u-" + role, Role: role, Source: panel.SourceLocal,
			CreatedAt: agora, ExpiresAt: agora.Add(time.Hour), LastSeenAt: agora}); err != nil {
			t.Fatal(err)
		}
	}
	api := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer tok-do-painel" {
			http.Error(w, "x", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v3.0/endpointSecurity/endpoints":
			w.Write([]byte(`{"items":[{"endpointName":"EQ1001","agentGuid":"g1","osPlatform":"windows","ipAddresses":["10.0.0.1"],"isolationStatus":"off",
				"eppAgent":{"status":"off","version":"14.0","lastConnectedDateTime":"2026-11-01T00:00:00Z","componentVersion":"latestVersion"},
				"edrSensor":{"connectivity":"connected","status":"enabled"}},
				{"endpointName":"SRV-FORA","agentGuid":"g9","osPlatform":"linux","eppAgent":{"status":"on","componentVersion":"outdatedVersion"}}]}`))
		case "/v3.0/asrm/vulnerableDevices":
			w.Write([]byte(`{"items":[{"id":"d1","deviceName":"EQ1001","ip":["10.0.0.1"],"cveRecords":[{"id":"CVE-2026-1234","globalExploitActivityLevel":"high",
				"mitigationStatus":"new","cvssScore":9.8,"exploitAttemptCount":4,"mitigationOption":{"windowsRemediations":{"minimalKbs":[{"kbId":"5050001"}]}}}]}]}`))
		case "/v3.0/asrm/highRiskDevices":
			w.Write([]byte(`{"items":[{"id":"d1","deviceName":"EQ1001","os":"Windows 11","riskScore":77,"ip":["10.0.0.1"]}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	svc := &visionone.Service{Store: st, Master: master, HTTP: api.Client(), BaseURL: api.URL,
		Machines: func(ctx context.Context) ([]visionone.Machine, error) { return FleetMachines(ctx, st) }}
	h := New(st, slog.New(slog.DiscardHandler), WithVisionOne(svc), WithCompliance(complianceUmaMaquina{}))
	req := func(method, path, cookie string, form url.Values) *httptest.ResponseRecorder {
		var body *strings.Reader
		if form != nil {
			body = strings.NewReader(form.Encode())
		} else {
			body = strings.NewReader("")
		}
		r := httptest.NewRequest(method, path, body)
		r.AddCookie(&http.Cookie{Name: "patchd_sessao", Value: cookie})
		if form != nil {
			r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	cfg := url.Values{"ligada": {"1"}, "regiao": {"us"}, "intervalo": {"6"}, "token": {"tok-do-painel"}}
	if r := req("POST", "/painel/visionone/config", leitor, cfg); r.Code != http.StatusForbidden {
		t.Fatalf("leitura configurou: %d", r.Code)
	}
	if loc := req("POST", "/painel/visionone/config", admin, cfg).Header().Get("Location"); !strings.Contains(loc, "salvo=1") {
		t.Fatalf("gravar: %s", loc)
	}
	if loc := req("POST", "/painel/visionone/testar", admin, url.Values{}).Header().Get("Location"); !strings.Contains(loc, "teste=1") {
		t.Fatalf("testar: %s", loc)
	}
	if loc := req("POST", "/painel/visionone/sincronizar", admin, url.Values{}).Header().Get("Location"); !strings.Contains(loc, "sincronizar=1") {
		t.Fatalf("sincronizar: %s", loc)
	}
	if _, err := svc.Sync(ctx); err != nil {
		t.Fatal(err)
	}
	b := req("GET", "/painel/visionone?aba=config", admin, nil).Body.String()
	if strings.Contains(b, "tok-do-painel") || !strings.Contains(b, "guardado: deixe vazio para manter") || !strings.Contains(b, "2 registro(s), 1 ligado(s)") {
		t.Fatalf("configuração: %s", b)
	}
	b = req("GET", "/painel/visionone", leitor, nil).Body.String()
	for _, quer := range []string{"<code>CVE-2026-1234</code>", "KB5050001", "aprove e instale o KB", "Agente de proteção desconectado", ">EQ1001</a>",
		"Máquinas do patchd que o Vision One não conhece", ">EQ1002</a>", "Padrões e módulos desatualizados", "SRV-FORA", "<b>77</b>"} {
		if !strings.Contains(b, quer) {
			t.Errorf("visão geral: falta %q", quer)
		}
	}
	if strings.Contains(b, "/painel/visionone/sincronizar") {
		t.Error("leitura vê o sincronizar")
	}
	b = req("GET", "/painel/maquinas/m1", leitor, nil).Body.String()
	for _, quer := range []string{"Trend Vision One", "ligado pelo nome", ">desconectado<", "Índice de risco do dispositivo: <b>77</b>", "CVE-2026-1234"} {
		if !strings.Contains(b, quer) {
			t.Errorf("máquina: falta %q", quer)
		}
	}
	ev, _ := st.AuditEvents(ctx, store.AuditFilter{Action: "visionone.config"})
	if len(ev) != 1 || strings.Contains(ev[0].Detail, "tok-do-painel") || !strings.Contains(ev[0].Detail, "token trocado") {
		t.Fatalf("auditoria: %+v", ev)
	}
}

// complianceUmaMaquina: a avaliação mínima para a página da máquina abrir.
type complianceUmaMaquina struct{}

func (complianceUmaMaquina) Fleet(context.Context) (protocol.ComplianceFleet, error) {
	return protocol.ComplianceFleet{}, nil
}
func (complianceUmaMaquina) Detail(_ context.Context, id string) (protocol.ComplianceDetail, bool, error) {
	return protocol.ComplianceDetail{MachineID: id, Hostname: "EQ1001", State: "em_dia"}, true, nil
}
func (complianceUmaMaquina) Items(context.Context) ([]protocol.MachineItems, error) { return nil, nil }
