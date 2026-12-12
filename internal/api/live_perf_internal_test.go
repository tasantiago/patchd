package api

import (
	"context"
	"log/slog"
	"os"
	"testing"
	"time"
)

// TestAoVivoComDoisMilEquipamentos (PATCHD_AOVIVO_PERF=1 e o PostgreSQL de teste): a leitura da
// página Ao vivo com 2.000 máquinas, uma hora de amostras por minuto (120 mil linhas) e 50 mil
// jobs. Mede e falha se passar de 2 s (a cópia de 10 s divide isso entre todas as telas).
func TestAoVivoComDoisMilEquipamentos(t *testing.T) {
	if os.Getenv("PATCHD_AOVIVO_PERF") != "1" {
		t.Skip("defina PATCHD_AOVIVO_PERF=1 (e PATCHD_TEST_DATABASE_URL)")
	}
	st, pool := shieldPG(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Minute)
	for _, q := range []string{
		`INSERT INTO machines (id, last_seen_at) SELECT 'perf-' || g, now() - (g % 30) * interval '1 minute' FROM generate_series(1, 2000) g`,
		`INSERT INTO perf_samples (machine_id, at, cpu, mem, disks)
		 SELECT 'perf-' || m, date_trunc('minute', now()) - k * interval '1 minute', (m * 7 + k) % 100, (m * 3 + k) % 100,
		        jsonb_build_object('C:', (m + k) % 100)
		 FROM generate_series(1, 2000) m, generate_series(1, 60) k`,
		`INSERT INTO jobs (machine_id, type, state, payload, signature, created_by, created_at, not_after, finished_at)
		 SELECT 'perf-' || (g % 2000 + 1), 'rescan', CASE WHEN g % 10 = 0 THEN 'falhou' ELSE 'concluido' END, '{}', 's', 't',
		        now() - (g % 72) * interval '1 hour', now() + interval '1 hour', now() - (g % 72) * interval '1 hour' + interval '5 minutes'
		 FROM generate_series(1, 50000) g`,
		`ANALYZE`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return now }}
	var best time.Duration
	for i := 0; i < 3; i++ {
		t0 := time.Now()
		d := a.readLive(ctx, now)
		took := time.Since(t0)
		if len(d.issues) > 0 {
			t.Fatalf("leitura com falha: %v", d.issues)
		}
		if i == 0 || took < best {
			best = took
		}
		if d.fleet.Total != 2000 || len(d.latest) != 2000 || len(d.series) < 59 {
			t.Fatalf("dados: total %d, mais recentes %d, série %d", d.fleet.Total, len(d.latest), len(d.series))
		}
	}
	t.Logf("leitura da página Ao vivo com 2.000 máquinas: %v (a melhor de 3)", best)
	if best > 2*time.Second {
		t.Errorf("leitura lenta: %v", best)
	}
}
