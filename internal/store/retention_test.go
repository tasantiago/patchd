package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestRetencao(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	// Histórico: a com 3 inventários e 2 buscas, b com 1 de cada. Tudo com 100 dias.
	for i, h := range []string{"a1", "a2", "a3"} {
		if _, err := st.SaveInventory(ctx, "a", protocol.InventoryReport{SchemaVersion: 1, Hash: h}); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := st.SaveInventory(ctx, "b", protocol.InventoryReport{SchemaVersion: 1, Hash: "b1"}); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"a", "a", "b"} {
		if err := st.SaveScan(ctx, id, protocol.PatchScanReport{SchemaVersion: protocol.PatchSchemaVersion}); err != nil {
			t.Fatal(err)
		}
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	mustExec(`UPDATE inventory_reports SET received_at = now() - interval '100 days'`)
	mustExec(`UPDATE scan_reports SET received_at = now() - interval '100 days'`)

	// Campanhas: encerrada velha (sai depois dos jobs), em andamento velha e encerrada nova (ficam).
	campanha := func(state, idade string) int64 {
		t.Helper()
		var id int64
		err := pool.QueryRow(ctx, `
			INSERT INTO campaigns (name, type, use_window, observe_sec, ttl_sec, state, created_by, updated_at)
			VALUES ('c', 'rescan', false, 0, 3600, $1, 'teste', now() - $2::interval) RETURNING id`, state, idade).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	velha, andamento, nova := campanha("concluida", "500 days"), campanha("em_andamento", "500 days"), campanha("cancelada", "10 days")
	job := func(state, idade string, camp any) {
		t.Helper()
		mustExec(`
			INSERT INTO jobs (machine_id, type, state, payload, signature, created_by, created_at, not_after, finished_at, campaign_id)
			VALUES ('a', 'rescan', $1, '{}', 'sig', 'teste', now() - $2::interval, now() - $2::interval + interval '1 hour',
			        CASE WHEN $1 IN ('pendente', 'entregue') THEN NULL ELSE now() - $2::interval END, $3)`, state, idade, camp)
	}
	job("concluido", "500 days", nil)       // sai
	job("expirado", "500 days", nil)        // sai
	job("concluido", "10 days", nil)        // fica: recente
	job("pendente", "500 days", nil)        // fica: não encerrado
	job("concluido", "500 days", velha)     // sai: campanha encerrada
	job("concluido", "500 days", andamento) // fica: campanha em andamento
	job("falhou", "500 days", nova)         // fica: campanha recente, mas o job é velho
	_ = nova
	// Das execuções velhas de uma campanha que repete, a mais nova fica (a próxima sai dela); as outras saem.
	primeira, ultima := campanha("concluida", "600 days"), campanha("concluida", "550 days")
	mustExec(`UPDATE campaigns SET origin_id = $1 WHERE id = $2`, primeira, ultima)
	mustExec(`INSERT INTO campaign_repeats (origin_id, kind, day, start_min, tz, next_at, set_by) VALUES ($1, 'mes', 1, 480, 'UTC', now(), 'ana')`, primeira)

	// Pedidos de ajuda: o encerrado velho sai com o histórico; o encerrado novo e o aberto velho
	// ficam. Anotação: só sai a que alguém já tinha apagado, faz tempo.
	pedido := func(state, idade string) {
		t.Helper()
		mustExec(`WITH p AS (
			INSERT INTO help_tickets (machine_id, account, category, body, state, created_at, updated_at, closed_at)
			VALUES ('a', 'ana', 'lento', 'x', $1, now() - $2::interval, now() - $2::interval, CASE WHEN $1 IN ('novo', 'atendendo') THEN NULL ELSE now() - $2::interval END) RETURNING id)
			INSERT INTO help_events (ticket_id, at, by_name, kind) SELECT id, now(), 'ana', 'aberto' FROM p`, state, idade)
	}
	pedido("resolvido", "500 days")
	pedido("cancelado", "500 days")
	pedido("resolvido", "10 days")
	pedido("atendendo", "500 days")
	// As fotos: a do pedido encerrado há 40 dias sai, e o pedido fica; a do encerrado há 10 fica.
	pedido("resolvido", "40 days")
	mustExec(`INSERT INTO help_photos (ticket_id, at, width, height, jpeg) SELECT id, now(), 1, 1, '\xff' FROM help_tickets WHERE created_at > now() - interval '90 days' OR state = 'atendendo'`)
	mustExec(`INSERT INTO machine_notes (machine_id, created_at, created_by, body, removed_at) VALUES
		('a', now() - interval '900 days', 'x', 'fica', NULL), ('a', now() - interval '900 days', 'x', 'sai', now() - interval '500 days'),
		('a', now() - interval '900 days', 'x', 'fica', now() - interval '10 days')`)

	r := Retention{History: 90 * 24 * time.Hour, Jobs: 400 * 24 * time.Hour}
	quer := PruneResult{Inventories: 2, Scans: 1, Jobs: 4, Campaigns: 2, Help: 3, Photos: 1}
	// Simulação: as contagens certas e nada apagado.
	got, err := st.Prune(ctx, r, time.Now(), true)
	if err != nil || got != quer {
		t.Fatalf("simulação: %+v %v (quer %+v)", got, err, quer)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM inventory_reports) + (SELECT count(*) FROM jobs) + (SELECT count(*) FROM campaigns)`).Scan(&n)
	if n != 4+7+5 {
		t.Fatalf("a simulação apagou: sobraram %d linhas", n)
	}
	// De verdade.
	if got, err := st.Prune(ctx, r, time.Now(), false); err != nil || got != quer {
		t.Fatalf("aplicação: %+v %v", got, err)
	}
	for _, id := range []string{"a", "b"} {
		if _, found, err := st.LatestInventory(ctx, id); !found || err != nil {
			t.Errorf("o inventário atual de %s precisa ficar: %v %v", id, found, err)
		}
		if _, found, err := st.LatestScan(ctx, id); !found || err != nil {
			t.Errorf("a busca atual de %s precisa ficar: %v %v", id, found, err)
		}
	}
	var tickets, events, notes int
	_ = pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM help_tickets), (SELECT count(*) FROM help_events), (SELECT count(*) FROM machine_notes WHERE body = 'fica')`).Scan(&tickets, &events, &notes)
	if tickets != 3 || events != 3 || notes != 2 {
		t.Errorf("ajuda: %d pedidos, %d linhas, %d anotações", tickets, events, notes)
	}
	var camps []int64
	rows, _ := pool.Query(ctx, `SELECT id FROM campaigns ORDER BY id`)
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		camps = append(camps, id)
	}
	rows.Close()
	if len(camps) != 3 || camps[0] != andamento || camps[2] != ultima {
		t.Errorf("campanhas que ficaram: %v (a encerrada velha sai)", camps)
	}
	// De novo: nada mais a apagar. E Jobs = 0 guarda os jobs para sempre.
	mustExec(`UPDATE jobs SET created_at = now() - interval '900 days', finished_at = now() - interval '900 days' WHERE state = 'concluido'`)
	if got, err := st.Prune(ctx, Retention{History: r.History}, time.Now(), false); err != nil || got.Total() != 0 {
		t.Errorf("sem retenção de jobs: %+v %v", got, err)
	}

	sizes, total, err := st.TableSizes(ctx)
	if err != nil || sizes["inventory_reports"] <= 0 || sizes["jobs"] <= 0 || total < sizes["inventory_reports"] {
		t.Errorf("tamanhos: %v %d %v", sizes, total, err)
	}
}
