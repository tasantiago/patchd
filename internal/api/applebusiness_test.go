package api_test

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/api"
	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
	"github.com/tasantiago/patchd/internal/machinebox"
)

type applePanelRepo struct {
	ab.Repository
	c        ab.Integration
	snapshot ab.Snapshot
	grants   map[string]bool
	queued   int
}

func (r *applePanelRepo) Integration(context.Context) (ab.Integration, error) { return r.c, nil }
func (r *applePanelRepo) Snapshot(context.Context) (ab.Snapshot, error)       { return r.snapshot, nil }
func (r *applePanelRepo) HasPermission(_ context.Context, _ string, p string) (bool, error) {
	return r.grants[p], nil
}
func (r *applePanelRepo) QueueSync(context.Context, string) error { r.queued++; return nil }
func (r *applePanelRepo) SyncHistory(context.Context, int) ([]ab.SyncRun, error) {
	return []ab.SyncRun{}, nil
}
func (r *applePanelRepo) Audits(context.Context, int) ([]ab.Audit, error) { return []ab.Audit{}, nil }

func TestApplePanelPermissionsSecretsAndEscaping(t *testing.T) {
	now := time.Now().UTC()
	yes := true
	c := ab.DefaultIntegration()
	c.Enabled = true
	c.ClientID = "BUSINESSAPI.public"
	c.KeyID = "public-key-id"
	c.SealedKey = []byte("PRIVATE-ENVELOPE-NEVER-RETURN")
	c.HasCredentials = true
	repo := &applePanelRepo{c: c, grants: map[string]bool{}, snapshot: ab.Snapshot{Devices: []ab.Device{{ID: "device-one", Serial: "MAC001", Name: `<script>bad()</script>`, Family: "Mac", Managed: &yes, SyncedAt: now, DetailsAt: &now, Details: &ab.DetailAttributes{OSVersion: "26.1", LastCheckIn: &now}}}}}
	master, err := machinebox.Generate()
	if err != nil {
		t.Fatal(err)
	}
	svc := ab.NewService(repo, master)
	h, _, log := ambientePaginas(t, api.WithAppleBusiness(svc))
	if w := pagina(h, "GET", "/painel/apple", sessaoTeste, nil); w.Code != 200 {
		t.Fatal("overview", w.Code)
	}
	for _, tab := range []string{"devices", "settings", "blueprints", "audit"} {
		w := pagina(h, "GET", "/painel/apple?tab="+tab, sessaoTeste, nil)
		if w.Code != 403 {
			t.Fatal("read role accessed restricted tab", tab, w.Code)
		}
	}
	if w := pagina(h, "POST", "/painel/apple/acoes/sync", sessaoTeste, url.Values{}); w.Code != 403 || repo.queued != 0 {
		t.Fatal("sync without grant", w.Code)
	}
	repo.grants[ab.PermissionSync] = true
	if w := pagina(h, "POST", "/painel/apple/acoes/sync", sessaoTeste, url.Values{}); w.Code != 303 || repo.queued != 1 {
		t.Fatal("delegated sync denied", w.Code)
	}
	if w := pagina(h, "POST", "/painel/apple/acoes/sync", sessaoTeste, url.Values{}, "Origin", "https://foreign.invalid"); w.Code != 403 || repo.queued != 1 {
		t.Fatal("CSRF allowed", w.Code)
	}
	repo.grants[ab.PermissionInventory] = true
	w := pagina(h, "GET", "/painel/apple?tab=devices", sessaoTeste, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), `<script>bad()`) || !strings.Contains(w.Body.String(), "&lt;script&gt;") {
		t.Fatal("escaping", w.Code, w.Body.String(), log.String())
	}
	w = pagina(h, "GET", "/api/v1/apple-business", sessaoTeste, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "PRIVATE-ENVELOPE") || strings.Contains(w.Body.String(), "sealed_key") {
		t.Fatal("JSON secret disclosure", w.Code, w.Body.String())
	}
	var decoded map[string]json.RawMessage
	if json.Unmarshal(w.Body.Bytes(), &decoded) != nil || decoded["inventory"] == nil {
		t.Fatal("JSON response invalid")
	}
	for _, tab := range []string{"settings", "overview", "blueprints", "configurations", "updates", "campaigns", "compliance", "sync", "audit"} {
		w = pagina(h, "GET", "/painel/apple?tab="+tab, sessaoAdmin, nil)
		if w.Code != 200 || strings.Contains(w.Body.String(), "PRIVATE-ENVELOPE") {
			t.Fatal("admin tab", tab, w.Code, w.Body.String())
		}
	}
	if strings.Contains(log.String(), "falha ao montar a página") || strings.Contains(log.String(), "PRIVATE-ENVELOPE") {
		t.Fatal("render failure or log disclosure", log.String())
	}
}
