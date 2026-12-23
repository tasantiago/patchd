package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// As buscas de várias máquinas de uma vez, e a conta dos Macs: a memória e o banco respondem igual.
func TestBuscasDeVariasMaquinas(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	type banco interface {
		SaveInventory(context.Context, string, protocol.InventoryReport) (bool, error)
		SaveScan(context.Context, string, protocol.PatchScanReport) error
		LatestScans(context.Context, []string) (map[string]protocol.PatchScanReport, error)
		MacCount(context.Context) (int, error)
		RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
	}
	for nome, st := range map[string]banco{"postgres": NewPostgres(pool), "memória": NewMemory()} {
		if m, err := st.LatestScans(ctx, nil); err != nil || len(m) != 0 {
			t.Errorf("%s: sem máquinas: %v %v", nome, m, err)
		}
		for id, so := range map[string]string{"mac-1": "macOS", "mac-2": "Mac OS X", "mac-3": "macOS", "pc-1": "Windows 11 Pro"} {
			if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id, OS: protocol.OSInfo{ID: "x", Name: so, Hostname: id}}); err != nil {
				t.Fatal(nome, err)
			}
		}
		for i, v := range []string{"26.7.4", "26.7.5"} { // vale a última
			rep := protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion, ScannedAt: time.Now().UTC().Add(time.Duration(i) * time.Minute),
				Scans: []protocol.ScanResult{{Source: "softwareupdate", Missing: []protocol.MissingUpdate{{ID: v, FixedVersion: v}}}}}
			if err := st.SaveScan(ctx, "mac-1", rep); err != nil {
				t.Fatal(nome, err)
			}
			if err := st.SaveScan(ctx, "pc-1", rep); err != nil {
				t.Fatal(nome, err)
			}
		}
		m, err := st.LatestScans(ctx, []string{"mac-1", "mac-2", "não-existe"})
		if err != nil || len(m) != 1 || m["mac-1"].Scans[0].Missing[0].FixedVersion != "26.7.5" {
			t.Errorf("%s: buscas: %+v %v", nome, m, err)
		}
		if n, err := st.MacCount(ctx); err != nil || n != 3 {
			t.Errorf("%s: Macs: %d %v", nome, n, err)
		}
		if ok, err := st.RetireMachine(ctx, "mac-3", "doado", "teste"); err != nil || !ok {
			t.Fatal(nome, err)
		}
		if n, err := st.MacCount(ctx); err != nil || n != 2 {
			t.Errorf("%s: Macs, com um aposentado: %d %v", nome, n, err)
		}
	}
}
