package api

import (
	"testing"
	"time"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/protocol"
)

func TestAppleCompliancePreservesCatalogFindings(t *testing.T) {
	now := time.Now().UTC()
	d := ab.Device{Family: "Mac", Name: "Apple-only Mac", DetailsAt: &now, Details: &ab.DetailAttributes{OSVersion: "26.1", LastCheckIn: &now}}
	c := appleCompliance{now: func() time.Time { return now }}
	conf := ab.DefaultIntegration()
	conf.Policy.MinimumVersion = "26.1"
	status := protocol.ComplianceStatus{State: "faltando", Pending: 2, PendingUnit: "CVEs", Exploited: 1, Reasons: []string{"catalog CVE evidence"}, Catalog: "SOFA"}
	result := c.merge(status, d, conf)
	if result.State != "faltando" || result.Pending != 2 || result.Exploited != 1 || result.Reasons[0] != "catalog CVE evidence" {
		t.Fatal("institutional minimum erased security findings", result)
	}
	status.State = "desconhecido"
	if r := c.merge(status, d, conf); r.State != "desconhecido" {
		t.Fatal("unknown catalog declared conformant", r)
	}
	conf.Policy.MinimumVersion = "26.2"
	if r := c.merge(status, d, conf); r.State != "faltando" || r.Pending != 3 {
		t.Fatal("institutional finding omitted", r)
	}
}
