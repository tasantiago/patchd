package applebusiness

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/machinebox"
)

func TestVersionBuildAndCompatibility(t *testing.T) {
	for _, tc := range []struct {
		installed, build, min, minBuild string
		met, known                      bool
	}{
		{"26.10", "", "26.9", "", true, true}, {"26.1", "25B99", "26.1", "25B100", false, true},
		{"26.1", "25B100", "26.1", "25B99", true, true}, {"26.1", "25B78a", "26.1", "25B78", false, false},
		{"26.1", "", "26.1", "25B78", false, false}, {"26.2", "", "26.1", "25B78", true, true},
		{"bad", "", "26.1", "", false, false},
	} {
		met, known := AtLeast(Evidence{Version: tc.installed, Build: tc.build}, tc.min, tc.minBuild)
		if met != tc.met || known != tc.known {
			t.Errorf("%+v => %v %v", tc, met, known)
		}
	}
	now := time.Now()
	past := now.Add(-time.Hour)
	future := now.Add(time.Hour)
	entries := []CatalogVersion{{Version: "26.1", Build: "25B78", Posting: &past, Expiration: &future, Models: []string{"Mac14,2"}}}
	if ok, known := compatibility(Device{ModelID: "Mac14,2"}, "26.1", "", entries, now); !ok || !known {
		t.Fatal("compatible model not accepted")
	}
	if ok, known := compatibility(Device{ModelID: "Mac14,2"}, "26.0", "", entries, now); !ok || !known {
		t.Fatal("institutional minimum incorrectly required an exact obsolete release")
	}
	if ok, known := compatibility(Device{ModelID: "Mac11,1"}, "26.1", "", entries, now); ok || !known {
		t.Fatal("unsupported model not identified")
	}
	if _, known := compatibility(Device{}, "26.1", "", entries, now); known {
		t.Fatal("missing model guessed")
	}
	if _, known := compatibility(Device{ModelID: "Mac14,2"}, "26.9", "", entries, now); known {
		t.Fatal("missing release guessed")
	}
}

func TestComplianceUnknownStaleAndHybridEvidence(t *testing.T) {
	now := time.Now().UTC()
	recent := now.Add(-time.Hour)
	old := now.Add(-72 * time.Hour)
	yes, no := true, false
	p := CompliancePolicy{MinimumVersion: "26.1", MaxAgeHours: 48, RequireFileVault: true, RequireFirewall: true}
	d := Device{Family: "Mac", DetailsAt: &now, Details: &DetailAttributes{OSVersion: "26.1", LastCheckIn: &recent, FileVault: &yes, Firewall: &yes}}
	if e := Evaluate(d, p, now); e.Status != StatusUpdated || !e.Eligible {
		t.Fatal(e)
	}
	d.Details.FileVault = nil
	if e := Evaluate(d, p, now); e.Status != StatusUnknown || e.Eligible {
		t.Fatal("unknown treated as disabled/conformant", e)
	}
	d.Details.FileVault = &no
	if e := Evaluate(d, p, now); e.Status != StatusPending || !e.Eligible {
		t.Fatal("disabled not pending", e)
	}
	d.Details.FileVault = &yes
	d.Details.LastCheckIn = &old
	if e := Evaluate(d, p, now); e.Status != StatusStale || e.Eligible {
		t.Fatal("stale data conformant", e)
	}
	d.Agent = &Evidence{Version: "26.1", Build: "25B78", Source: "patchd_agent", ObservedAt: now.Add(-time.Minute)}
	if e := Evaluate(d, p, now); e.Status != StatusUnknown {
		t.Fatal("old MDM security reused", e)
	}
	d.Details.LastCheckIn = &recent
	if e := Evaluate(d, p, now); e.Status != StatusUpdated || e.Evidence.Source != "patchd_agent" || e.Evidence.FileVaultSource != "apple_business" {
		t.Fatal("hybrid provenance lost", e)
	}
	d.Conflict = "duplicate serial"
	if e := Evaluate(d, p, now); e.Status != StatusPolicyConflict {
		t.Fatal(e)
	}
	d.Exception = &Exception{Reason: "authorized maintenance", Until: now.Add(time.Hour)}
	if e := Evaluate(d, p, now); e.Status != StatusException || e.Eligible {
		t.Fatal("exception included in denominator", e)
	}
	if NormalizeSerial("To be filled by O.E.M.") != "" || NormalizeSerial(" macserial001 ") != "MACSERIAL001" {
		t.Fatal("serial normalization differs from agent")
	}
}

type webhookTestRepo struct {
	Repository
	c   Integration
	ids map[string]bool
}

func (r *webhookTestRepo) Integration(context.Context) (Integration, error) { return r.c, nil }
func (r *webhookTestRepo) QueueAppleWebhook(_ context.Context, id string, _ time.Time) (bool, error) {
	if r.ids[id] {
		return false, nil
	}
	r.ids[id] = true
	return true, nil
}

func TestWebhookAuthenticityReplayAndNoInventedUpdateEvents(t *testing.T) {
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	pub, _ := machinebox.Public(master)
	secret := []byte(strings.Repeat("webhook-secret-", 3))
	sealed, err := machinebox.Seal(pub, webhookPurpose, secret)
	if err != nil {
		t.Fatal(err)
	}
	r := &webhookTestRepo{c: Integration{Enabled: true, SealedWebhookSecret: sealed}, ids: map[string]bool{}}
	svc := NewService(r, master)
	now := time.Now().UTC()
	svc.Now = func() time.Time { return now }
	body := []byte(fmt.Sprintf(`{"data":{"type":"webhookDeliveries","id":"delivery-one","attributes":{"sentDateTime":%q}}}`, now.Format(time.RFC3339)))
	sign := func(b []byte) string {
		h := hmac.New(sha256.New, secret)
		_, _ = h.Write(b)
		return "hmacsha256=" + hex.EncodeToString(h.Sum(nil))
	}
	if err = svc.AcceptWebhook(context.Background(), body, sign(body)); err != nil {
		t.Fatal(err)
	}
	if err = svc.AcceptWebhook(context.Background(), body, sign(body)); err != nil || len(r.ids) != 1 {
		t.Fatal("duplicate not idempotent", err)
	}
	if err = svc.AcceptWebhook(context.Background(), append(body, ' '), sign(body)); err == nil {
		t.Fatal("tampered body accepted")
	}
	svc.Now = func() time.Time { return now.Add(10 * time.Minute) }
	if err = svc.AcceptWebhook(context.Background(), body, sign(body)); err == nil {
		t.Fatal("old replay accepted")
	}
	// No download/installation/reboot progress is inferred from any notification.
	if len(r.ids) != 1 {
		t.Fatal("unexpected event processing")
	}
}

func TestPilotRequiresFreshEvidenceAndObservation(t *testing.T) {
	now := time.Now().UTC()
	confirmed := now.Add(-2 * time.Hour)
	spec := CampaignSpec{PilotIDs: []string{"pilot"}, StartsAt: now.Add(-4 * time.Hour), ObserveHours: 1}
	rows := []CampaignDevice{{DeviceID: "pilot", Pilot: true, Status: StatusUpdated, LastPoll: &confirmed}}
	current := map[string]CampaignDevice{"pilot": {DeviceID: "pilot", Status: StatusUpdated}}
	if !pilotCanAdvance(spec, rows, current, now) {
		t.Fatal("confirmed pilot did not release the next batch")
	}
	spec.ObserveHours = 3
	if pilotCanAdvance(spec, rows, current, now) {
		t.Fatal("observation interval ignored")
	}
	spec.ObserveHours = 1
	spec.StartsAt = now.Add(-30 * time.Minute)
	if pilotCanAdvance(spec, rows, current, now) {
		t.Fatal("pre-campaign evidence bypassed observation")
	}
	spec.StartsAt = now.Add(-4 * time.Hour)
	for _, status := range []string{StatusStale, StatusException, StatusUnknown, StatusPending} {
		current["pilot"] = CampaignDevice{Status: status}
		if pilotCanAdvance(spec, rows, current, now) {
			t.Fatalf("pilot without current confirmation released batch: %s", status)
		}
	}
	if !pilotCanAdvance(CampaignSpec{}, nil, nil, now) {
		t.Fatal("campaign without pilot blocked")
	}
}

func TestBlueprintConflictIncludesOtherMacPolicies(t *testing.T) {
	mac := []string{"PLATFORM_MACOS"}
	configurations := map[string]ConfigurationAttributes{
		"updates":   {Type: "SOFTWARE_UPDATE", Platforms: mac},
		"vault-a":   {Type: "FILEVAULT", Platforms: mac},
		"vault-b":   {Type: "FILEVAULT", Platforms: mac},
		"ios-vault": {Type: "FILEVAULT", Platforms: []string{"PLATFORM_IOS"}},
	}
	target := Blueprint{Configurations: []Resource{{ID: "updates"}, {ID: "vault-a"}}}
	for _, tc := range []struct {
		id       string
		conflict bool
	}{
		{"updates", false}, {"vault-a", false}, {"vault-b", true}, {"ios-vault", false}, {"missing", true},
	} {
		other := Blueprint{Configurations: []Resource{{ID: tc.id}}}
		if got := blueprintConfigurationConflict(target, other, configurations); got != tc.conflict {
			t.Errorf("%s: conflict=%v, want %v", tc.id, got, tc.conflict)
		}
	}
}
