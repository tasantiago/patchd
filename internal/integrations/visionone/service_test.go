package visionone

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/machinebox"
)

func TestVinculoPorNomeEIP(t *testing.T) {
	m := NewMatcher([]Machine{{ID: "m1", Hostname: "EQ1001.exemplo.local", IPs: []string{"10.0.0.1"}}, {ID: "m2", Hostname: "EQ1002", IPs: []string{"10.0.0.2"}},
		{ID: "m3", Hostname: "DUPLICADA", IPs: []string{"10.0.0.3"}}, {ID: "m4", Hostname: "duplicada", IPs: []string{"10.0.0.4", "127.0.0.1"}}})
	for _, tc := range []struct {
		name    string
		ips     []string
		id, via string
	}{
		{"eq1001", nil, "m1", ViaName}, {"EQ1002.outro.dominio", nil, "m2", ViaName},
		{"DUPLICADA", []string{"10.0.0.4"}, "m4", ViaIP}, {"DUPLICADA", nil, "", ""},
		{"desconhecida", []string{"10.0.0.1", "10.0.0.2"}, "", ""}, {"desconhecida", []string{"127.0.0.1"}, "", ""},
		{"10.0.0.2", []string{"10.0.0.2"}, "m2", ViaIP},
	} {
		if id, via := m.Match(tc.name, tc.ips); id != tc.id || via != tc.via {
			t.Errorf("%s %v: %s %s (queria %s %s)", tc.name, tc.ips, id, via, tc.id, tc.via)
		}
	}
}

type lojaFalsa struct {
	c      Config
	sealed []byte
	res    []SyncResult
}

func (l *lojaFalsa) VisionOneConfig(context.Context) (Config, error) {
	c := l.c
	c.SealedToken, c.HasToken = l.sealed, len(l.sealed) > 0
	return c, nil
}
func (l *lojaFalsa) SaveVisionOneConfig(_ context.Context, enabled bool, region string, interval int, sealed []byte, by string) error {
	l.c.Enabled, l.c.Region, l.c.IntervalHours, l.c.UpdatedBy = enabled, region, interval, by
	if sealed != nil {
		l.sealed = sealed
	}
	return nil
}
func (l *lojaFalsa) ClearVisionOneToken(context.Context, string) error { l.sealed = nil; return nil }
func (l *lojaFalsa) RequestVisionOneSync(context.Context) error {
	now := time.Now()
	l.c.SyncRequested = &now
	return nil
}
func (l *lojaFalsa) SaveVisionOneSync(_ context.Context, r SyncResult) error {
	l.res = append(l.res, r)
	l.c.SyncRequested, l.c.LastSync = nil, &r.Status.Finished
	return nil
}
func (l *lojaFalsa) WithAdvisoryLock(ctx context.Context, _ int64, fn func(context.Context) error) (bool, error) {
	return true, fn(ctx)
}

// O token é selado com a chave mestra (não fica em claro na loja); a sincronização grava as
// seções que deram certo e a falha (403 do CREM) só na seção dela.
func TestServicoSelaOTokenESincroniza(t *testing.T) {
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	var base string
	srv, _ := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-segredo" {
			http.Error(w, "x", http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v3.0/endpointSecurity/endpoints":
			w.Write([]byte(strings.Replace(docEndpoints, `,"nextLink":"%s/v3.0/endpointSecurity/endpoints?skipToken=abc"`, "", 1)))
		case "/v3.0/asrm/vulnerableDevices":
			w.Write([]byte(docVulnerable))
		case "/v3.0/asrm/highRiskDevices":
			http.Error(w, "x", http.StatusForbidden)
		}
	})
	base = srv.URL
	loja := &lojaFalsa{c: DefaultConfig()}
	s := &Service{Store: loja, Master: master, HTTP: srv.Client(), BaseURL: base,
		Machines: func(context.Context) ([]Machine, error) { return []Machine{{ID: "m1", Hostname: "EQ1001"}}, nil }}
	if err := s.Save(context.Background(), true, "us", 6, "", "ana"); err == nil {
		t.Fatal("ligou sem token")
	}
	if err := s.Save(context.Background(), true, "us", 6, "tok-segredo", "ana"); err != nil {
		t.Fatal(err)
	}
	if len(loja.sealed) == 0 || strings.Contains(string(loja.sealed), "tok-segredo") {
		t.Fatal("token não selado")
	}
	if err := s.Save(context.Background(), true, "eu", 12, "", "rui"); err != nil || len(loja.sealed) == 0 || loja.c.Region != "eu" {
		t.Fatalf("mudar sem trocar o token: %v", err)
	}
	if err := s.Test(context.Background()); err != nil {
		t.Fatal(err)
	}
	st, err := s.Sync(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	r := loja.res[0]
	if !st.Endpoints.OK || st.Endpoints.Matched != 1 || !st.CVEs.OK || st.CVEs.Count != 1 || st.Risk.OK || !strings.Contains(st.Risk.Error, "créditos") {
		t.Fatalf("estado: %+v", st)
	}
	if r.Risk != nil || len(r.Endpoints) != 1 || r.Endpoints[0].MachineID != "m1" || r.CVEs[0].MachineID != "m1" || r.CVEs[0].KBs[0] != "KB4534273" {
		t.Fatalf("resultado: %+v", r)
	}
	// Sem a chave mestra, nada abre.
	s2 := &Service{Store: loja, Master: nil}
	if err := s2.Test(context.Background()); !errors.Is(err, ErrNoMaster) {
		t.Errorf("sem chave: %v", err)
	}
	if err := s2.Save(context.Background(), true, "us", 6, "outro", "x"); !errors.Is(err, ErrNoMaster) {
		t.Errorf("selar sem chave: %v", err)
	}
	// O vencimento: pedido, nunca sincronizado, ou o intervalo passado.
	now := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	s.Now = func() time.Time { return now }
	last := now.Add(-time.Hour)
	c := Config{Enabled: true, HasToken: true, IntervalHours: 6, LastSync: &last}
	if s.due(c) {
		t.Error("vencida antes do intervalo")
	}
	c.SyncRequested = &now
	if !s.due(c) {
		t.Error("pedida e não vencida")
	}
	c.Enabled = false
	if s.due(c) {
		t.Error("desligada vencida")
	}
}

// Por dispositivo, as CVEs mais exploradas ficam, até o limite; as repetidas contam uma vez.
func TestCVEsPorDispositivoComLimite(t *testing.T) {
	var cves []CVERecord
	for i := 0; i < MaxCVEsPerDevice+50; i++ {
		cves = append(cves, CVERecord{ID: fmt.Sprintf("CVE-2026-%05d", i), ExploitActivity: "low", CVSS: 5})
	}
	cves = append(cves, CVERecord{ID: "CVE-2026-99999", ExploitActivity: "high", CVSS: 9}, CVERecord{ID: "cve-2026-99999", ExploitActivity: "high"})
	rows := CVERowsOf([]VulnerableDevice{{ID: "d1", DeviceName: "x", CVEs: cves}}, NewMatcher(nil))
	if len(rows) != MaxCVEsPerDevice || rows[0].CVE != "CVE-2026-99999" {
		t.Fatalf("%d linhas, primeira %s", len(rows), rows[0].CVE)
	}
}

// Identificadores que não são CVE-AAAA-NNNN ficam (os de fabricante); os fora da regra do banco
// são ignorados, sem derrubar a gravação.
func TestIdentificadoresDeVulnerabilidade(t *testing.T) {
	for in, want := range map[string]string{
		"cve-2026-1234": "CVE-2026-1234", " CVE-2026-12345 ": "CVE-2026-12345", "ZDI-26-001": "ZDI-26-001", "MS26-001": "MS26-001",
		"GHSA-xxxx-yyyy": "GHSA-xxxx-yyyy", "": "", "com espaço": "", "CVE-2026-1234; DROP": "", strings.Repeat("A", 65): "",
	} {
		if got := VulnID(in); got != want {
			t.Errorf("%q: %q (queria %q)", in, got, want)
		}
	}
	rows := CVERowsOf([]VulnerableDevice{{ID: "d1", DeviceName: "x", CVEs: []CVERecord{{ID: "ZDI-26-001"}, {ID: "inválido com espaço"}, {ID: "cve-2026-0001"}}}}, NewMatcher(nil))
	if len(rows) != 2 {
		t.Fatalf("linhas: %+v", rows)
	}
}
