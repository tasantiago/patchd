package visionone

import (
	"bytes"
	"encoding/json"
	"strings"
	"time"
)

// Strings aceita uma lista de textos ou um texto só (a documentação mostra os dois).
type Strings []string

func (s *Strings) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if bytes.Equal(b, []byte("null")) {
		*s = nil
		return nil
	}
	if len(b) > 0 && b[0] == '"' {
		var one string
		if err := json.Unmarshal(b, &one); err != nil {
			return err
		}
		*s = Strings{one}
		return nil
	}
	var many []any
	if err := json.Unmarshal(b, &many); err != nil {
		return err
	}
	out := make(Strings, 0, len(many))
	for _, v := range many {
		if t, ok := v.(string); ok && strings.TrimSpace(t) != "" {
			out = append(out, strings.TrimSpace(t))
		}
	}
	*s = out
	return nil
}

// Time aceita a data RFC 3339 ou vazio.
type Time struct{ time.Time }

func (t *Time) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil || strings.TrimSpace(s) == "" {
		t.Time = time.Time{}
		return nil
	}
	v, err := time.Parse(time.RFC3339, strings.TrimSpace(s))
	if err != nil {
		t.Time = time.Time{}
		return nil // data ilegível vale como ausente: não derruba a sincronização
	}
	t.Time = v.UTC()
	return nil
}

// Endpoint é um endpoint do inventário do Vision One (GET /v3.0/endpointSecurity/endpoints).
// Fica só o que serve à segurança do parque; o último usuário não é guardado.
type Endpoint struct {
	AgentGUID       string  `json:"agentGuid"`
	EndpointName    string  `json:"endpointName"`
	DisplayName     string  `json:"displayName"`
	Type            string  `json:"type"` // desktop, server
	OSName          string  `json:"osName"`
	OSPlatform      string  `json:"osPlatform"` // windows, mac, linux...
	OSVersion       string  `json:"osVersion"`
	LastUsedIP      string  `json:"lastUsedIp"`
	IPAddresses     Strings `json:"ipAddresses"`
	IsolationStatus string  `json:"isolationStatus"` // on, off, unknown
	EPPAgent        *struct {
		Status           string  `json:"status"` // on, off, unknown
		Version          string  `json:"version"`
		LastConnected    Time    `json:"lastConnectedDateTime"`
		LastScanned      Time    `json:"lastScannedDateTime"`
		ComponentVersion string  `json:"componentVersion"` // outdatedVersion, latestVersion...
		ProductNames     Strings `json:"productNames"`
		PolicyName       string  `json:"policyName"`
	} `json:"eppAgent"`
	EDRSensor *struct {
		Connectivity  string `json:"connectivity"` // connected, disconnected
		Status        string `json:"status"`       // enabled, disabled...
		Version       string `json:"version"`
		LastConnected Time   `json:"lastConnectedDateTime"`
	} `json:"edrSensor"`
}

// VulnerableDevice é um dispositivo com CVEs (GET /v3.0/asrm/vulnerableDevices).
type VulnerableDevice struct {
	ID          string      `json:"id"`
	DeviceName  string      `json:"deviceName"`
	Criticality string      `json:"criticality"`
	IP          Strings     `json:"ip"`
	LastScanned Time        `json:"lastScannedDateTime"`
	CVEs        []CVERecord `json:"cveRecords"`
}

// CVERecord é uma CVE num dispositivo, com o que a Trend indica para corrigir.
type CVERecord struct {
	ID               string  `json:"id"`
	ExploitActivity  string  `json:"globalExploitActivityLevel"` // high, medium, low
	EventRisk        string  `json:"eventRiskLevel"`
	MitigationStatus string  `json:"mitigationStatus"` // new, inProgress, closed, dismissed, accepted, mitigated
	CVSS             float64 `json:"cvssScore"`
	ExploitAttempts  int     `json:"exploitAttemptCount"`
	Published        Time    `json:"publishedDateTime"`
	Components       Strings `json:"affectedComponents"`
	Mitigation       struct {
		Windows struct {
			MinimalKBs []struct {
				KBID string `json:"kbId"`
			} `json:"minimalKbs"`
		} `json:"windowsRemediations"`
		Linux []LinuxRemediation `json:"linuxRemediations"`
	} `json:"mitigationOption"`
}

// LinuxRemediation: o pacote e a versão que corrigem, com o aviso da distribuição.
type LinuxRemediation struct {
	Package      string `json:"packageName"`
	Distribution string `json:"productDistribution"`
	Advisory     string `json:"securityAdvisoryId"`
	AdvisoryLink string `json:"securityAdvisoryLink"`
	MinVersion   string `json:"minimumPatchedPackageVersion"`
}

// KBs: os KBs mínimos que a Trend indica, com o prefixo KB.
func (r CVERecord) KBs() []string {
	var out []string
	for _, k := range r.Mitigation.Windows.MinimalKBs {
		id := strings.TrimPrefix(strings.ToUpper(strings.TrimSpace(k.KBID)), "KB")
		if id != "" {
			out = append(out, "KB"+id)
		}
	}
	return out
}

// RiskDevice é um dispositivo com o índice de risco (GET /v3.0/asrm/highRiskDevices).
type RiskDevice struct {
	ID         string  `json:"id"`
	DeviceName string  `json:"deviceName"`
	OS         string  `json:"os"`
	RiskScore  int     `json:"riskScore"`
	IP         Strings `json:"ip"`
}
