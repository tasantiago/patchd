package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/identity"
	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoCheckin interface {
	contratoEnrollment
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	CheckIn(ctx context.Context, id, agentVersion, inventoryHash string, viaTLS bool) (bool, error)
	CheckinTLS(ctx context.Context, id string) (*bool, error)
	Machines(ctx context.Context) ([]protocol.MachineSummary, error)
}

func testarCheckin(t *testing.T, st contratoCheckin) {
	ctx := context.Background()
	_, h := identity.NewSecret(identity.EnrollmentPrefix)
	if _, err := st.CreateEnrollmentToken(ctx, h, "checkin", time.Now().Add(time.Hour), 1); err != nil {
		t.Fatal(err)
	}
	m := comChaves("4b1f0c6e8a2d4e5f9a7b3c1d2e3f4a5b", "", "")
	if _, err := st.Enroll(ctx, h, m); err != nil {
		t.Fatal(err)
	}
	inv := inv("aaaa", "1")
	if v, err := st.CheckinTLS(ctx, m.ID); err != nil || v != nil {
		t.Fatalf("canal antes do primeiro check-in: %v %v (quer nil)", v, err)
	}

	if known, err := st.CheckIn(ctx, m.ID, "v0.4.0", inv.Hash, false); err != nil || known {
		t.Fatalf("sem inventário guardado: %t %v", known, err)
	}
	if _, err := st.SaveInventory(ctx, m.ID, inv); err != nil {
		t.Fatal(err)
	}
	antes, _ := st.Machines(ctx)
	time.Sleep(20 * time.Millisecond) // mais que um salto do relógio do Windows (16 ms)
	if known, err := st.CheckIn(ctx, m.ID, "v0.4.0", inv.Hash, false); err != nil || !known {
		t.Fatalf("com o mesmo hash: %t %v", known, err)
	}
	depois, _ := st.Machines(ctx)
	if !depois[0].LastSeenAt.After(antes[0].LastSeenAt) {
		t.Errorf("o check-in atualiza o último contato: %v → %v", antes[0].LastSeenAt, depois[0].LastSeenAt)
	}
	if _, err := st.CheckIn(ctx, m.ID, "v0.5.1", inv.Hash, true); err != nil {
		t.Fatal(err)
	}
	if l, _ := st.Machines(ctx); l[0].AgentVersion != "v0.5.1" {
		t.Errorf("a lista mostra a versão do último check-in: %q", l[0].AgentVersion)
	}
	if v, err := st.CheckinTLS(ctx, m.ID); err != nil || v == nil || !*v {
		t.Errorf("canal depois de um check-in por TLS: %v %v", v, err)
	}
	if l, _ := st.Machines(ctx); l[0].CheckinTLS == nil || !*l[0].CheckinTLS {
		t.Errorf("a lista mostra o canal do último check-in: %v", l[0].CheckinTLS)
	}
	if known, _ := st.CheckIn(ctx, m.ID, "v0.4.0", "sha256:outro", false); known {
		t.Error("hash diferente não é conhecido")
	}
	if v, err := st.CheckinTLS(ctx, m.ID); err != nil || v == nil || *v {
		t.Errorf("canal depois de um check-in por HTTP: %v %v", v, err)
	}
	if v, err := st.CheckinTLS(ctx, "ffffffffffffffffffffffffffffffff"); err != nil || v != nil {
		t.Errorf("máquina desconhecida: %v %v", v, err)
	}
}

func TestCheckinMemoria(t *testing.T) { testarCheckin(t, NewMemory()) }

func TestCheckinPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarCheckin(t, NewPostgres(pool))
}

func TestPruneScansPreservaAAtual(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	for _, id := range []string{"a", "b"} {
		for range 3 {
			if err := st.SaveScan(ctx, id, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion}); err != nil {
				t.Fatal(err)
			}
		}
	}
	// Envelhece todas as buscas: 100 dias atrás.
	if _, err := pool.Exec(ctx, "UPDATE scan_reports SET received_at = now() - interval '100 days'"); err != nil {
		t.Fatal(err)
	}
	n, err := st.PruneScans(ctx, time.Now().Add(-90*24*time.Hour))
	if err != nil || n != 4 {
		t.Fatalf("esperadas 4 buscas apagadas (as antigas, não as atuais): %d %v", n, err)
	}
	for _, id := range []string{"a", "b"} {
		if _, found, err := st.LatestScan(ctx, id); !found || err != nil {
			t.Errorf("a busca atual de %s precisa sobreviver: %t %v", id, found, err)
		}
	}
}
