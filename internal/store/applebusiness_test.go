package store

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/campaign"
	"github.com/tasantiago/patchd/internal/identity"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/machinebox"
	"github.com/tasantiago/patchd/internal/protocol"
)

type appleFixture struct {
	mu                                                      sync.Mutex
	version                                                 string
	orgFailure, mdmFailure, emptyMDM, duplicate, associated bool
	emptyBlueprints                                         bool
	writes                                                  int
	seen                                                    time.Time
}

func (f *appleFixture) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/token":
		fmt.Fprint(w, `{"access_token":"mock-token-never-real","token_type":"Bearer","expires_in":3600,"scope":"business.api"}`)
	case "/v1/orgDevices":
		if f.orgFailure {
			w.WriteHeader(403)
			return
		}
		extra := ""
		if f.duplicate {
			extra = `,{"type":"orgDevices","id":"org2","attributes":{"serialNumber":"MACSERIAL001","productFamily":"Mac","productType":"Mac14,2"}}`
		}
		fmt.Fprintf(w, `{"data":[{"type":"orgDevices","id":"org1","attributes":{"serialNumber":"MACSERIAL001","deviceModel":"MacBook Air","productFamily":"Mac","productType":"Mac14,2","wifiMacAddress":"02:12:34:56:78:90"}}%s]}`, extra)
	case "/v1/mdmDevices":
		if f.mdmFailure {
			w.WriteHeader(403)
			return
		}
		if f.emptyMDM {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"type":"mdmDevices","id":"mdm1","attributes":{"serialNumber":"MACSERIAL001","deviceName":"Mac Financeiro","productFamily":"Mac"}}]}`)
	case "/v1/mdmDevices/mdm1/details":
		fmt.Fprintf(w, `{"data":{"type":"mdmDeviceDetails","id":"mdm1","attributes":{"serialNumber":"MACSERIAL001","deviceName":"Mac Financeiro","platform":"macOS","osVersion":%q,"isFileVaultEnabled":true,"isFirewallEnabled":true,"lastCheckInDateTime":%q}}}`, f.version, f.seen.Format(time.RFC3339Nano))
	case "/v1/blueprints":
		if f.emptyBlueprints {
			fmt.Fprint(w, `{"data":[]}`)
			return
		}
		fmt.Fprint(w, `{"data":[{"type":"blueprints","id":"pilot","attributes":{"name":"macOS - Piloto","description":"configured in Apple","status":"ACTIVE"}}]}`)
	case "/v1/blueprints/pilot":
		fmt.Fprint(w, `{"data":{"type":"blueprints","id":"pilot","attributes":{"name":"macOS - Piloto","description":"configured in Apple","status":"ACTIVE"}}}`)
	case "/v1/configurations":
		fmt.Fprint(w, `{"data":[{"type":"configurations","id":"updates","attributes":{"type":"SOFTWARE_UPDATE","name":"Prazo Apple","configuredForPlatforms":["PLATFORM_MACOS"]}}]}`)
	case "/v1/blueprints/pilot/relationships/configurations":
		fmt.Fprint(w, `{"data":[{"type":"configurations","id":"updates"}]}`)
	case "/v1/blueprints/pilot/relationships/orgDevices":
		if r.Method == "POST" {
			f.writes++
			f.associated = true
			w.WriteHeader(204)
			return
		}
		if f.associated {
			fmt.Fprint(w, `{"data":[{"type":"orgDevices","id":"org1"}]}`)
		} else {
			fmt.Fprint(w, `{"data":[]}`)
		}
	case "/v1/blueprints/pilot/relationships/apps", "/v1/blueprints/pilot/relationships/packages":
		fmt.Fprint(w, `{"data":[]}`)
	default:
		w.WriteHeader(404)
	}
}

func newAppleTest(t *testing.T) (*Postgres, *ab.Service, *appleFixture, []byte) {
	t.Helper()
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	pg := NewPostgres(pool)
	f := &appleFixture{version: "26.0", seen: time.Now().UTC().Truncate(time.Microsecond).Add(-time.Hour)}
	server := httptest.NewTLSServer(http.HandlerFunc(f.serve))
	t.Cleanup(server.Close)
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	svc := ab.NewService(pg, master)
	svc.Factory = func(c ab.Credentials, o ab.Options) (*ab.Client, error) {
		o.HTTP = server.Client()
		o.BaseURL = server.URL + "/v1/"
		o.TokenURL = server.URL + "/token"
		return ab.NewClient(c, o)
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})
	c := ab.DefaultIntegration()
	c.Enabled = true
	c.ClientID = "BUSINESSAPI.test"
	c.KeyID = "test-key"
	c.Policy.MinimumVersion = "26.1"
	if err = svc.SaveConfiguration(ctx, c, keyPEM, nil, "test-admin"); err != nil {
		t.Fatal(err)
	}
	return pg, svc, f, keyPEM
}

func TestApplePostgresSyncAndCredentials(t *testing.T) {
	pg, svc, f, key := newAppleTest(t)
	ctx := context.Background()
	if err := sincronizaApple(ctx, svc, "test-admin"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := pg.Snapshot(ctx)
	if err != nil || len(snapshot.Devices) != 1 {
		t.Fatal(snapshot, err)
	}
	d := snapshot.Devices[0]
	if d.MachineID == "" || d.OrgID != "org1" || d.MDMID != "mdm1" || d.Managed == nil || !*d.Managed || d.Details == nil || d.Details.FileVault == nil || !*d.Details.FileVault {
		t.Fatalf("import: %+v", d)
	}
	machines, err := pg.Machines(ctx)
	if err != nil || len(machines) != 1 || machines[0].ID != d.MachineID || machines[0].AgentVersion != "" || !machines[0].LastSeenAt.Equal(f.seen) {
		t.Fatal("unified inventory/check-in", machines, err)
	}
	var source string
	if err = pg.pool.QueryRow(ctx, `SELECT management_source FROM inventory_reports WHERE machine_id=$1`, d.MachineID).Scan(&source); err != nil || source != "apple_business" {
		t.Fatal(source, err)
	}
	c, err := pg.Integration(ctx)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(c.SealedKey, key) || bytes.Contains(raw, key) || bytes.Contains(raw, []byte("sealed")) || bytes.Contains(raw, []byte("PRIVATE KEY")) {
		t.Fatal("credential exposed")
	}
	if plain, e := machinebox.Open(svc.Master, "apple-business-key", c.SealedKey); e != nil || !bytes.Equal(plain, key) {
		t.Fatal("encrypted credential roundtrip", e)
	}
	if err = sincronizaApple(ctx, svc, "test-admin"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.orgFailure = true
	f.emptyMDM = true
	f.mu.Unlock()
	if err = sincronizaApple(ctx, svc, "test-admin"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d = snapshot.Devices[0]
	if d.OrgPresent == nil || !*d.OrgPresent || d.Managed == nil || *d.Managed || d.Details == nil {
		t.Fatal("partial sync lost observations", d)
	}
	runs, err := pg.SyncHistory(ctx, 10)
	if err != nil || len(runs) != 3 || runs[0].State != "partial" || runs[0].OrgComplete || !runs[0].MDMComplete {
		t.Fatal("partial sync history", runs, err)
	}
	machines, err = pg.Machines(ctx)
	if err != nil || len(machines) != 1 {
		t.Fatal("partial sync removed inventory", machines, err)
	}
	if err = pg.AuthorizeBlueprint(ctx, "pilot", true, "local declared policy", "admin"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.emptyBlueprints = true
	f.mu.Unlock()
	if err = sincronizaApple(ctx, svc, "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil || len(snapshot.Blueprints) != 1 || snapshot.Blueprints[0].Present || !snapshot.Blueprints[0].Authorized || snapshot.Blueprints[0].PolicyMetadata != "local declared policy" {
		t.Fatal("absent Blueprint deleted history or remained active", snapshot, err)
	}
	old := c
	c.Name = "Rotated settings"
	if err = svc.SaveConfiguration(ctx, c, nil, nil, "admin"); err != nil {
		t.Fatal(err)
	}
	if err = svc.SaveConfiguration(ctx, old, nil, nil, "other-admin"); !errors.Is(err, ab.ErrConflict) {
		t.Fatal("lost update accepted", err)
	}
}

func TestApplePostgresEnrollmentReusesCanonicalIdentity(t *testing.T) {
	pg, svc, _, _ := newAppleTest(t)
	ctx := context.Background()
	if err := sincronizaApple(ctx, svc, "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := pg.Snapshot(ctx)
	canonical := snapshot.Devices[0].MachineID
	_, hash := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := pg.CreateEnrollmentToken(ctx, hash, "test", time.Now().Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	evidence := protocol.IdentityEvidence{OSFamily: "darwin", Serial: "MACSERIAL001", HardwareUUID: "11111111-2222-3333-4444-555555555555", MACs: []string{"02:12:34:56:78:90"}}
	keys, _ := identity.Normalize(evidence)
	_, credential := identity.NewSecret(identity.CredentialPrefix)
	nm := identity.NewMachine{ID: identity.NewMachineID(), Evidence: evidence, Keys: keys, CredentialHash: credential, AgentVersion: "v0.test"}
	if _, err := pg.EnrollWithApple(ctx, hash, &nm); err != nil {
		t.Fatal(err)
	}
	if nm.ID != canonical {
		t.Fatalf("duplicate created %s != %s", nm.ID, canonical)
	}
	rep := protocol.InventoryReport{SchemaVersion: 1, AgentVersion: "v0.test", CollectedAt: time.Now().UTC().Add(-72 * time.Hour), OS: protocol.OSInfo{Family: "darwin", ID: "macos", Name: "macOS", Version: "26.1", Build: "25B78", Hostname: "Mac Agent"}, Hardware: &protocol.Hardware{Manufacturer: "Apple", Model: "Mac14,2", SerialNumber: "MACSERIAL001"}}
	rep.Hash, _ = rep.ContentHash()
	if _, err := pg.SaveInventory(ctx, nm.ID, rep); err != nil {
		t.Fatal(err)
	}
	if err := sincronizaApple(ctx, svc, "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := pg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := snapshot.Devices[0]
	if d.Agent == nil || d.Agent.Build != "25B78" || d.MachineID != canonical {
		t.Fatal("agent evidence not retained", d)
	}
	current, found, err := pg.LatestInventory(ctx, canonical)
	if err != nil || !found || current.AgentVersion != "v0.test" || current.OS.Hostname != "Mac Agent" {
		t.Fatal("Apple overwrote richer agent inventory", current, err)
	}
	machines, err := pg.Machines(ctx)
	if err != nil || len(machines) != 1 {
		t.Fatal("duplicate machines", machines, err)
	}
	if known, e := pg.CheckInAll(ctx, canonical, Checkin{AgentVersion: "v0.test", InventoryHash: rep.Hash, At: time.Now()}); e != nil || !known {
		t.Fatal("inventory content not confirmed", known, e)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	proof := snapshot.Devices[0].Evidence(time.Now(), 48*time.Hour)
	if proof == nil || proof.Source != "patchd_agent" || proof.Build != "25B78" {
		t.Fatal("unchanged inventory became stale despite a matching check-in", proof)
	}
	if known, e := pg.CheckInAll(ctx, canonical, Checkin{AgentVersion: "v0.test", InventoryHash: "different-hash", At: time.Now()}); e != nil || known {
		t.Fatal("mismatch accepted", known, e)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	proof = snapshot.Devices[0].Evidence(time.Now(), 48*time.Hour)
	if proof == nil || proof.Source != "apple_business" || proof.Version != "26.0" {
		t.Fatal("mismatching check-in falsely renewed agent evidence", proof)
	}
}

func TestApplePostgresDuplicateAndLockRecovery(t *testing.T) {
	pg, svc, f, _ := newAppleTest(t)
	ctx := context.Background()
	f.mu.Lock()
	f.duplicate = true
	f.emptyMDM = true
	f.mu.Unlock()
	if err := sincronizaApple(ctx, svc, "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, err := pg.Snapshot(ctx)
	if err != nil || len(snapshot.Devices) != 2 {
		t.Fatal(err, snapshot)
	}
	for _, d := range snapshot.Devices {
		if d.Conflict == "" || d.MachineID != "" {
			t.Fatal("duplicate auto-associated", d)
		}
	}
	if _, err = pg.StartSync(ctx, ab.SyncRun{StartedAt: time.Now(), State: "running", By: "crashed"}); err != nil {
		t.Fatal(err)
	}
	entered := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- pg.WithAppleLock(ctx, func(context.Context) error { close(entered); <-release; return nil })
	}()
	<-entered
	if err = pg.WithAppleLock(ctx, func(context.Context) error { return nil }); !errors.Is(err, ab.ErrBusy) {
		t.Fatal("duplicate lock accepted", err)
	}
	close(release)
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	runs, err := pg.SyncHistory(ctx, 10)
	if err != nil || runs[0].State != "interrupted" {
		t.Fatal("crashed run not recovered", runs, err)
	}
	c, _ := pg.Integration(ctx)
	stale := runs[0]
	stale.State = "complete"
	finished := time.Now().UTC()
	stale.FinishedAt = &finished
	if err = pg.SaveSnapshot(ctx, snapshot, c.Revision, stale); !errors.Is(err, ab.ErrConflict) {
		t.Fatal("old worker committed after losing ownership", err)
	}
	if err = pg.SetPermissions(ctx, "operator", []string{ab.PermissionSync}, "admin"); err != nil {
		t.Fatal(err)
	}
	yes, err := pg.HasPermission(ctx, "operator", ab.PermissionSync)
	if err != nil || !yes {
		t.Fatal("grant not saved", err)
	}
	yes, _ = pg.HasPermission(ctx, "operator", ab.PermissionConfigure)
	if yes {
		t.Fatal("privilege escalation")
	}
}

func TestApplePostgresCampaignDryRunAnd204Evidence(t *testing.T) {
	pg, svc, f, _ := newAppleTest(t)
	ctx := context.Background()
	if err := sincronizaApple(ctx, svc, "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, _ := pg.Snapshot(ctx)
	if err := pg.AuthorizeBlueprint(ctx, "pilot", true, "prazo declarado de dois dias; conferir no portal", "admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := pg.pool.Exec(ctx, `INSERT INTO apple_versions(product_version,build,extra,prerequisite_build,devices,supported_devices) VALUES('26.1','25B78','','',1,ARRAY['Mac14,2']); INSERT INTO catalog_feeds(source,hash) VALUES('apple-gdmf','fixture')`); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	spec := ab.CampaignSpec{Name: "Mac Piloto", BlueprintID: "pilot", MinimumVersion: "26.1", StartsAt: now.Add(-time.Minute), Deadline: now.Add(7 * 24 * time.Hour), DeviceIDs: []string{snapshot.Devices[0].ID}, BatchSize: 10}
	p, err := svc.PreviewCampaign(ctx, spec)
	if err != nil || p.Counts[ab.StatusAssociation] != 1 {
		t.Fatal("dry run", p, err)
	}
	if p.WriteAllowed {
		t.Fatal("initially writable")
	}
	if _, err = svc.CreateCampaign(ctx, spec, p.Hash, "admin"); !errors.Is(err, ab.ErrReadOnly) {
		t.Fatal("read-only ignored", err)
	}
	f.mu.Lock()
	writes := f.writes
	f.mu.Unlock()
	if writes != 0 {
		t.Fatal("dry run performed write")
	}
	c, _ := pg.Integration(ctx)
	c.ReadOnly = false
	c.BlueprintsEnabled = true
	c.CampaignsEnabled = true
	if err = svc.SaveConfiguration(ctx, c, nil, nil, "admin"); err != nil {
		t.Fatal(err)
	}
	p, err = svc.PreviewCampaign(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc.CreateCampaign(ctx, spec, p.Hash, "admin")
	if err != nil {
		t.Fatal(err)
	}
	// Run the real persisted worker and stop after the first acknowledged link.
	worker, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { svc.Run(worker, silencioso()); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for {
		f.mu.Lock()
		n := f.writes
		f.mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("worker did not associate")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
	rows, err := pg.AppleCampaignDevices(ctx, id)
	if err != nil || len(rows) != 1 {
		t.Fatal(rows, err)
	}
	if rows[0].Status == ab.StatusUpdated {
		t.Fatal("HTTP 204 claimed installation")
	}
	if !strings.Contains(rows[0].Status, "associ") {
		t.Fatal("association not recorded", rows)
	}
	sharedBefore, foundBefore, e := pg.Campaign(ctx, id)
	if e != nil || !foundBefore {
		t.Fatal(e)
	}
	if _, err = campaign.Change(ctx, pg, sharedBefore, campaign.OpCancel, "admin"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	associated := f.associated
	f.mu.Unlock()
	if !associated {
		t.Fatal("cancel removed Apple policy")
	}
	shared, found, err := pg.Campaign(ctx, id)
	if err != nil || !found || shared.Provider != "apple_business" || shared.State != "cancelada" {
		t.Fatal("campaign not shared", shared, err)
	}
}

func TestApplePostgresAgentFirstAndAgentOnlyProjection(t *testing.T) {
	pg, svc, _, _ := newAppleTest(t)
	ctx := context.Background()
	_, token := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := pg.CreateEnrollmentToken(ctx, token, "agents", time.Now().Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for i, serial := range []string{"MACSERIAL001", "ONLYAGENT002"} {
		evidence := protocol.IdentityEvidence{OSFamily: "darwin", Serial: serial, HardwareUUID: fmt.Sprintf("11111111-2222-3333-4444-%012d", i+1)}
		keys, _ := identity.Normalize(evidence)
		_, credential := identity.NewSecret(identity.CredentialPrefix)
		nm := identity.NewMachine{ID: identity.NewMachineID(), Evidence: evidence, Keys: keys, CredentialHash: credential, AgentVersion: "v0.test"}
		if _, err := pg.Enroll(ctx, token, nm); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, nm.ID)
		rep := protocol.InventoryReport{SchemaVersion: 1, AgentVersion: "v0.test", CollectedAt: time.Now().UTC(), OS: protocol.OSInfo{Family: "darwin", ID: "macos", Name: "macOS", Version: "26.1", Build: "25B78", Hostname: serial}, Hardware: &protocol.Hardware{Manufacturer: "Apple", Model: "Mac14,2", SerialNumber: serial}}
		rep.Hash, _ = rep.ContentHash()
		if _, err := pg.SaveInventory(ctx, nm.ID, rep); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := pg.Snapshot(ctx)
	if err != nil || len(snapshot.Devices) != 2 {
		t.Fatal("agent-only Macs absent from unified view", snapshot, err)
	}
	if err = sincronizaApple(ctx, svc, "test"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil || len(snapshot.Devices) != 2 {
		t.Fatal("agent-first import duplicated identities", snapshot, err)
	}
	for _, d := range snapshot.Devices {
		switch d.Serial {
		case "MACSERIAL001":
			if d.MachineID != ids[0] || d.OrgID != "org1" || d.MDMID != "mdm1" || !d.HasAgent {
				t.Fatal("agent-first correlation", d)
			}
		case "ONLYAGENT002":
			if d.MachineID != ids[1] || d.Managed == nil || *d.Managed || d.OrgID != "" || d.MDMID != "" {
				t.Fatal("invented Apple management", d)
			}
		}
	}
	if err = pg.AuthorizeBlueprint(ctx, "pilot", true, "", "admin"); err != nil {
		t.Fatal(err)
	}
	spec := ab.CampaignSpec{Name: "All Macs", BlueprintID: "pilot", MinimumVersion: "26.1", StartsAt: time.Now().UTC(), Deadline: time.Now().Add(24 * time.Hour).UTC(), BatchSize: 25}
	for _, d := range snapshot.Devices {
		spec.DeviceIDs = append(spec.DeviceIDs, d.ID)
	}
	p, err := svc.PreviewCampaign(ctx, spec)
	if err != nil || p.Counts[ab.StatusNoMDM] != 1 {
		t.Fatal("agent-only Mac silently omitted from preview", p, err)
	}
	if _, err = pg.pool.Exec(ctx, `DELETE FROM machines WHERE id=$1`, ids[1]); err != nil {
		t.Fatal("Apple projection prevented explicit inventory removal", err)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil || len(snapshot.Devices) != 1 {
		t.Fatal("removed agent-only device resurrected", snapshot, err)
	}
	if _, err = pg.RetireMachine(ctx, ids[0], "test", "admin"); err != nil {
		t.Fatal(err)
	}
	snapshot, err = pg.Snapshot(ctx)
	if err != nil || !snapshot.Devices[0].Retired {
		t.Fatal("retirement not preserved", snapshot, err)
	}
	spec.DeviceIDs = []string{snapshot.Devices[0].ID}
	p, err = svc.PreviewCampaign(ctx, spec)
	if err != nil || p.Counts[ab.StatusOutOfScope] != 1 {
		t.Fatal("retired machine remained eligible", p, err)
	}
}
