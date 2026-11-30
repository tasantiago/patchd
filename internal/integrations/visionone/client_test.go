package visionone

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

// As respostas de exemplo da documentação da API (com nomes e endereços de exemplo).
const (
	docEndpoints = `{"items":[{"endpointName":"EQ1001","agentGuid":"94222d63-90da-a1eb-a051-a85d6b61f5fe","type":"desktop","displayName":"EQ1001",
"osName":"Windows 11","osPlatform":"windows","osVersion":"10.0.22621","lastUsedIp":"192.168.1.100","lastLoggedOnUser":"Example user","isolationStatus":"off",
"ipAddresses":["192.168.1.100","10.1.1.253"],"serialNumber":123456,
"eppAgent":{"endpointGroup":"Computers","productNames":["Trend Micro Apex One as a Service"],"policyName":"Padrão","status":"on",
"lastConnectedDateTime":"2026-11-29T10:00:00Z","version":"14.0.1.2","lastScannedDateTime":"2026-11-29T09:00:00Z","componentVersion":"outdatedVersion"},
"edrSensor":{"connectivity":"connected","version":"1.2.3.4","lastConnectedDateTime":"2026-11-29T10:00:00Z","status":"enabled"}}],
"count":1,"totalCount":2,"nextLink":"%s/v3.0/endpointSecurity/endpoints?skipToken=abc"}`
	docEndpoints2 = `{"items":[{"endpointName":"SRV-ARQ","agentGuid":"g2","type":"server","osPlatform":"linux","ipAddresses":"10.9.9.9"}],"count":1,"totalCount":2}`
	docVulnerable = `{"items":[{"id":"9c94bd33-c589-48c4-9431-dace397b0067","deviceName":"EQ1001","criticality":"high","ip":["192.168.1.100"],
"lastScannedDateTime":"2026-11-29T06:08:33Z","cveRecords":[{"id":"CVE-2019-0808","globalExploitActivityLevel":"high","eventRiskLevel":"high","mitigationStatus":"new",
"mitigationOption":{"windowsRemediations":{"minimalKbs":[{"kbId":"4534273","osOrApplicationVersions":[null],"releaseDate":"2020-01-14"}]},
"linuxRemediations":[{"packageName":"php","productDistribution":"CentOs Linux 7","securityAdvisoryId":"RHSA-2019:3286","securityAdvisoryLink":"https://access.redhat.com/errata/RHSA-2019:3286","minimumPatchedPackageVersion":"5.4.16-46.el7","releaseDate":"2019-10-24"}]},
"cvssScore":7.8,"affectedComponents":["windows_server_2008"],"protectionRules":[{"id":"34777","product":"TP","name":"x"}],"exploitAttemptCount":12,"publishedDateTime":"2022-05-21T06:08:33Z"}]}],
"count":1,"totalCount":1}`
	docRisk = `{"items":[{"id":"9c94bd33","deviceName":"EQ1001","os":"Windows 11","riskScore":84,"lastLogonUser":"Administrator","ip":["192.168.1.100"]}]}`
)

func servidor(t *testing.T, h http.HandlerFunc) (*httptest.Server, *Client) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	c, err := NewClient("us", "tok-123", Options{HTTP: srv.Client(), BaseURL: srv.URL, Wait: func(context.Context, time.Duration) error { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	return srv, c
}

func TestLeituraComPaginasEModelos(t *testing.T) {
	var base string
	srv, c := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok-123" || strings.Contains(r.URL.RawQuery, "tok-123") {
			http.Error(w, "x", http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/v3.0/endpointSecurity/endpoints" && r.URL.Query().Get("skipToken") == "abc":
			w.Write([]byte(docEndpoints2))
		case r.URL.Path == "/v3.0/endpointSecurity/endpoints":
			if top := r.URL.Query().Get("top"); top != "1000" && top != "10" {
				t.Errorf("top: %s", r.URL.RawQuery)
			}
			w.Write([]byte(strings.Replace(docEndpoints, "%s", base, 1)))
		case r.URL.Path == "/v3.0/asrm/vulnerableDevices":
			if r.URL.Query().Get("cveDetectionStatus") != "affected" || r.URL.Query().Get("top") != "50" {
				t.Errorf("parâmetros: %s", r.URL.RawQuery)
			}
			w.Write([]byte(docVulnerable))
		case r.URL.Path == "/v3.0/asrm/highRiskDevices":
			w.Write([]byte(docRisk))
		default:
			http.NotFound(w, r)
		}
	})
	base = srv.URL
	ctx := context.Background()
	eps, err := c.Endpoints(ctx)
	if err != nil || len(eps) != 2 {
		t.Fatalf("endpoints: %+v %v", eps, err)
	}
	e := eps[0]
	if e.EndpointName != "EQ1001" || e.EPPAgent == nil || e.EPPAgent.Status != "on" || e.EPPAgent.ComponentVersion != "outdatedVersion" ||
		e.EPPAgent.LastConnected.IsZero() || e.EDRSensor.Connectivity != "connected" || len(e.IPAddresses) != 2 || eps[1].IPAddresses[0] != "10.9.9.9" {
		t.Fatalf("endpoint: %+v", e)
	}
	vd, err := c.VulnerableDevices(ctx)
	if err != nil || len(vd) != 1 || len(vd[0].CVEs) != 1 {
		t.Fatalf("vulneráveis: %+v %v", vd, err)
	}
	cve := vd[0].CVEs[0]
	if cve.ID != "CVE-2019-0808" || cve.CVSS != 7.8 || cve.ExploitActivity != "high" || cve.ExploitAttempts != 12 || len(cve.KBs()) != 1 || cve.KBs()[0] != "KB4534273" ||
		cve.Mitigation.Linux[0].MinVersion != "5.4.16-46.el7" {
		t.Fatalf("CVE: %+v", cve)
	}
	risk, err := c.HighRiskDevices(ctx)
	if err != nil || risk[0].RiskScore != 84 {
		t.Fatalf("risco: %+v %v", risk, err)
	}
	if err := c.Test(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestNextLinkParaOutroLugarEErros(t *testing.T) {
	calls := 0
	_, c := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		switch r.URL.Path {
		case "/v3.0/endpointSecurity/endpoints":
			w.Write([]byte(`{"items":[],"nextLink":"https://atacante.exemplo/v3.0/endpointSecurity/endpoints?skipToken=x"}`))
		case "/v3.0/asrm/vulnerableDevices":
			http.Error(w, "x", http.StatusForbidden)
		case "/v3.0/asrm/highRiskDevices":
			if calls < 3 {
				w.Header().Set("Retry-After", "1")
				http.Error(w, "x", http.StatusTooManyRequests)
				return
			}
			w.Write([]byte(`{"items":[]}`))
		default:
			http.Error(w, "x", http.StatusUnauthorized)
		}
	})
	ctx := context.Background()
	if _, err := c.Endpoints(ctx); err == nil || !strings.Contains(err.Error(), "outro endereço") {
		t.Errorf("nextLink de outro host: %v", err)
	}
	if _, err := c.VulnerableDevices(ctx); !errors.Is(err, ErrForbidden) {
		t.Errorf("403: %v", err)
	}
	if _, err := c.HighRiskDevices(ctx); err != nil {
		t.Errorf("429 com nova tentativa: %v", err)
	}
	c.base.Path = ""
	if err := c.get(ctx, c.base.String()+"/outro", &struct{}{}, maxResponseBytes); !errors.Is(err, ErrUnauthorized) || strings.Contains(err.Error(), "tok-123") {
		t.Errorf("401: %v", err)
	}
}

func TestClienteRecusaConfiguracaoRuim(t *testing.T) {
	for _, tc := range []struct{ region, token, base string }{
		{"us", "", ""}, {"us", "com espaço", ""}, {"marte", "t", ""}, {"us", "t", "https://outro.exemplo"}, {"us", "t", "http://127.0.0.1"},
	} {
		if _, err := NewClient(tc.region, tc.token, Options{BaseURL: tc.base}); err == nil {
			t.Errorf("aceito: %+v", tc)
		}
	}
	c, err := NewClient("eu", "t", Options{})
	if err != nil || c.base.Host != "api.eu.xdr.trendmicro.com" {
		t.Fatalf("região: %+v %v", c, err)
	}
}

// A página de CVEs grande demais: a leitura recomeça com 10 por página; a resposta é lida
// direto do corpo, até o limite.
func TestPaginaDeCVEsGrandeDemais(t *testing.T) {
	var tops []string
	_, c := servidor(t, func(w http.ResponseWriter, r *http.Request) {
		top := r.URL.Query().Get("top")
		tops = append(tops, top)
		if top == "50" {
			// mais que o limite de teste: uma lista enorme de dispositivos vazios
			w.Write([]byte(`{"items":[`))
			for i := 0; i < 2000; i++ {
				if i > 0 {
					w.Write([]byte(","))
				}
				w.Write([]byte(`{"id":"d","deviceName":"x","cveRecords":[]}`))
			}
			w.Write([]byte(`]}`))
			return
		}
		w.Write([]byte(docVulnerable))
	})
	// O limite real é 96 MiB; aqui, a mesma lógica com um limite pequeno.
	q := url.Values{"top": {"50"}}
	_, err := list[VulnerableDevice](context.Background(), c, "/v3.0/asrm/vulnerableDevices", q, limits{pages: 10, bytes: 4096})
	if !errors.Is(err, errTooBig) || !strings.Contains(err.Error(), "maior que") {
		t.Fatalf("limite: %v", err)
	}
	q.Set("top", "10")
	got, err := list[VulnerableDevice](context.Background(), c, "/v3.0/asrm/vulnerableDevices", q, limits{pages: 10, bytes: 4096})
	if err != nil || len(got) != 1 || len(tops) != 2 || tops[1] != "10" {
		t.Fatalf("com 10 por página: %+v %v %v", got, err, tops)
	}
	if got, err := c.VulnerableDevices(context.Background()); err != nil || len(got) != 2000 {
		t.Fatalf("com o limite real, 50 por página cabem: %d %v", len(got), err)
	}
	// Com o limite apertado, o VulnerableDevices recomeça sozinho com 10 por página.
	old := cveLimits
	cveLimits = limits{pages: 10, bytes: 4096}
	defer func() { cveLimits = old }()
	tops = nil
	if got, err := c.VulnerableDevices(context.Background()); err != nil || len(got) != 1 || len(tops) != 2 || tops[0] != "50" || tops[1] != "10" {
		t.Fatalf("recomeço com 10: %d %v %v", len(got), err, tops)
	}
}
