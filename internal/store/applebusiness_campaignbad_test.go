package store

import (
	"context"
	"testing"
	"time"

	ab "github.com/tasantiago/patchd/internal/integrations/applebusiness"
)

// Uma campanha Apple ilegível não para as outras: a de especificação quebrada (lida primeiro,
// a mais nova) é pulada com o erro, e a boa segue e faz a associação. Antes, a ilegível
// devolvia erro e nenhuma campanha andava, a cada minuto, para sempre.
func TestCampanhaAppleIlegivelNaoParaAsOutras(t *testing.T) {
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
	c, _ := pg.Integration(ctx)
	c.ReadOnly, c.BlueprintsEnabled, c.CampaignsEnabled = false, true, true
	if err := svc.SaveConfiguration(ctx, c, nil, nil, "admin"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	spec := ab.CampaignSpec{Name: "Mac Piloto", BlueprintID: "pilot", MinimumVersion: "26.1", StartsAt: now.Add(-time.Minute),
		Deadline: now.Add(7 * 24 * time.Hour), DeviceIDs: []string{snapshot.Devices[0].ID}, BatchSize: 10}
	p, err := svc.PreviewCampaign(ctx, spec)
	if err != nil {
		t.Fatal(err)
	}
	id, err := svc.CreateCampaign(ctx, spec, p.Hash, "admin")
	if err != nil {
		t.Fatal(err)
	}
	// A ilegível: a mesma linha, com a especificação quebrada; id maior, lida primeiro.
	if _, err := pg.pool.Exec(ctx, `INSERT INTO campaigns (name, type, sources, use_window, observe_sec, ttl_sec, state, created_by, provider, provider_spec)
		SELECT 'ilegivel', type, sources, use_window, observe_sec, ttl_sec, state, created_by, provider, '{"starts_at": 5}'::jsonb FROM campaigns WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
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
			t.Fatal("a campanha boa não andou com a ilegível na frente")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	<-done
}
