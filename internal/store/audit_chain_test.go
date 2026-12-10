package store

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

// A trilha encadeada na memória: a corrente fecha, e alterar um evento a quebra.
func TestTrilhaEncadeadaNaMemoria(t *testing.T) {
	m := NewMemory()
	ctx := context.Background()
	for i := range 5 {
		if err := m.RecordAudit(ctx, AuditEvent{Username: "thyago", Action: "teste.acao", Target: fmt.Sprint(i), Detail: "evento " + fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	c, err := m.VerifyAuditChain(ctx)
	if err != nil || !c.OK() || c.Chained != 5 || c.LastID != 5 || c.FirstID != 1 || c.LastHash == "" {
		t.Fatalf("íntegra: %+v %v", c, err)
	}
	if id, h, _ := m.AuditAnchor(ctx); id != 5 || h != c.LastHash {
		t.Fatalf("âncora: %d %s", id, h)
	}
	m.audit[2].Detail = "alterado"
	if c, _ := m.VerifyAuditChain(ctx); c.OK() || c.BrokenID != 3 || !strings.Contains(c.Problem, "alterado") {
		t.Fatalf("alterado: %+v", c)
	}
	m.audit[2].Detail = "evento 2"
	m.audit = append(m.audit[:1], m.audit[2:]...) // apaga o segundo
	if c, _ := m.VerifyAuditChain(ctx); c.OK() || c.BrokenID != 3 || !strings.Contains(c.Problem, "apagado") {
		t.Fatalf("apagado: %+v", c)
	}
}

// No PostgreSQL: o gatilho encadeia (o hash do banco é o mesmo do Go), as gravações ao mesmo
// tempo não embaralham a corrente, os eventos de antes ficam como legado, a retenção não quebra
// e as adulterações aparecem.
func TestTrilhaEncadeadaNoBanco(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	antes := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "0097" {
			b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
			antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := migrate(ctx, pool, silencioso(), antes, "m"); err != nil {
		t.Fatal(err)
	}
	pg := NewPostgres(pool)
	velho := time.Now().Add(-48 * time.Hour)
	for i := range 2 {
		if err := pg.RecordAudit(ctx, AuditEvent{At: velho, Username: "antes", Action: "teste.legado", Detail: fmt.Sprint(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	// Gravações ao mesmo tempo.
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := pg.RecordAudit(ctx, AuditEvent{Username: "thyago", Source: "ad", Action: "teste.concorrente", Target: fmt.Sprint(i),
				Detail: "ação com acento e símbolos: ç ã | : 1:2", Remote: "10.0.0.1", RequestID: fmt.Sprintf("req-%d", i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	c, err := pg.VerifyAuditChain(ctx)
	if err != nil || !c.OK() || c.Chained != 30 || c.Legacy != 2 || c.LastHash == "" {
		t.Fatalf("íntegra: %+v %v", c, err)
	}
	if id, h, err := pg.AuditAnchor(ctx); err != nil || id != c.LastID || h != c.LastHash {
		t.Fatalf("âncora: %d %s %v", id, h, err)
	}
	// O Go calcula o mesmo hash que o banco (a memória e o banco seguem a mesma regra).
	rows, err := pool.Query(ctx, `SELECT id, at, username, source, action, target, detail, remote, request_id, prev_hash, hash FROM audit_events WHERE hash <> '' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for rows.Next() {
		var e AuditEvent
		if err := rows.Scan(&e.ID, &e.At, &e.Username, &e.Source, &e.Action, &e.Target, &e.Detail, &e.Remote, &e.RequestID, &e.PrevHash, &e.Hash); err != nil {
			t.Fatal(err)
		}
		if got := AuditHash(e.PrevHash, e); got != e.Hash {
			t.Fatalf("evento %d: Go %s, banco %s", e.ID, got, e.Hash)
		}
		ids = append(ids, e.ID)
	}
	rows.Close()

	// A retenção apaga os mais antigos: a corrente continua íntegra.
	if _, err := pool.Exec(ctx, `DELETE FROM audit_events WHERE id <= $1`, ids[2]); err != nil {
		t.Fatal(err)
	}
	if c, _ := pg.VerifyAuditChain(ctx); !c.OK() || c.Legacy != 0 || c.FirstID != ids[3] || c.Chained != 27 {
		t.Fatalf("depois da retenção: %+v", c)
	}
	// Um evento do meio apagado.
	if _, err := pool.Exec(ctx, `DELETE FROM audit_events WHERE id = $1`, ids[10]); err != nil {
		t.Fatal(err)
	}
	if c, _ := pg.VerifyAuditChain(ctx); c.OK() || c.BrokenID != ids[11] || !strings.Contains(c.Problem, "apagado") {
		t.Fatalf("apagado: %+v", c)
	}
	// Alterado com a proteção desligada (só o dono da tabela consegue).
	for _, q := range []string{`ALTER TABLE audit_events DISABLE TRIGGER audit_events_sem_update`,
		fmt.Sprintf(`UPDATE audit_events SET detail = 'alterado' WHERE id = %d`, ids[5]),
		`ALTER TABLE audit_events ENABLE TRIGGER audit_events_sem_update`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	if c, _ := pg.VerifyAuditChain(ctx); c.OK() || c.BrokenID != ids[5] || !strings.Contains(c.Problem, "alterado") {
		t.Fatalf("alterado: %+v", c)
	}
	// O UPDATE continua recusado com a proteção ligada.
	if _, err := pool.Exec(ctx, `UPDATE audit_events SET detail = 'x' WHERE id = $1`, ids[6]); err == nil {
		t.Fatal("UPDATE aceito")
	}
	// Inserido com o gatilho de encadeamento desligado: sem hash, depois da corrente.
	for _, q := range []string{`ALTER TABLE audit_events DISABLE TRIGGER audit_events_encadeia`,
		`INSERT INTO audit_events (username, action) VALUES ('intruso', 'teste.sem_hash')`,
		`ALTER TABLE audit_events ENABLE TRIGGER audit_events_encadeia`} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	var semHash int64
	_ = pool.QueryRow(ctx, `SELECT id FROM audit_events WHERE username = 'intruso'`).Scan(&semHash)
	// Conserta os dois primeiros problemas para ver o terceiro sozinho.
	if _, err := pool.Exec(ctx, `DELETE FROM audit_events WHERE id <= $1`, ids[10]); err != nil {
		t.Fatal(err)
	}
	if c, _ := pg.VerifyAuditChain(ctx); c.OK() || c.BrokenID != semHash || !strings.Contains(c.Problem, "sem hash") {
		t.Fatalf("sem hash: %+v", c)
	}
}

// O filtro por lista de ações (o aviso de segurança), na memória e no banco.
func TestFiltroDaAuditoriaPorAcoes(t *testing.T) {
	ctx := context.Background()
	testar := func(t *testing.T, st interface {
		RecordAudit(context.Context, AuditEvent) error
		AuditEvents(context.Context, AuditFilter) ([]AuditEvent, error)
	}) {
		for _, a := range []string{"patch.aprovar", "terminal.abrir", "login.ok", "bios.senha.revelar", "terminal.abrir"} {
			if err := st.RecordAudit(ctx, AuditEvent{Username: "u", Action: a}); err != nil {
				t.Fatal(err)
			}
		}
		got, err := st.AuditEvents(ctx, AuditFilter{Actions: []string{"terminal.abrir", "bios.senha.revelar"}})
		if err != nil || len(got) != 3 || got[0].Action != "terminal.abrir" || got[1].Action != "bios.senha.revelar" {
			t.Fatalf("ações: %+v %v", got, err)
		}
		if all, _ := st.AuditEvents(ctx, AuditFilter{}); len(all) != 5 {
			t.Fatalf("sem filtro: %d", len(all))
		}
	}
	t.Run("memória", func(t *testing.T) { testar(t, NewMemory()) })
	t.Run("banco", func(t *testing.T) {
		pool := bancoDeTeste(t)
		if err := Migrate(ctx, pool, silencioso()); err != nil {
			t.Fatal(err)
		}
		testar(t, NewPostgres(pool))
	})
}

// RemoteAccessStates: o RustDesk de cada máquina ativa que o informou (a aposentada não).
func TestEstadosDoAcessoRemoto(t *testing.T) {
	ctx := context.Background()
	testar := func(t *testing.T, st interface {
		SaveInventory(context.Context, string, protocol.InventoryReport) (bool, error)
		SaveHostState(context.Context, string, *protocol.MachineState, string) error
		RemoteAccessStates(context.Context) (map[string]protocol.RemoteAccessState, error)
		RetireMachine(context.Context, string, string, string) (bool, error)
	}, criar func(id string)) {
		agora := time.Now().UTC().Truncate(time.Second)
		for _, id := range []string{"aaaa-0001", "aaaa-0002", "aaaa-0003"} {
			criar(id)
		}
		_ = st.SaveHostState(ctx, "aaaa-0001", &protocol.MachineState{CollectedAt: agora, RemoteAccess: &protocol.RemoteAccessState{Installed: true, ID: "123456789", CheckedAt: agora}}, "")
		_ = st.SaveHostState(ctx, "aaaa-0002", &protocol.MachineState{CollectedAt: agora}, "")
		_ = st.SaveHostState(ctx, "aaaa-0003", &protocol.MachineState{CollectedAt: agora, RemoteAccess: &protocol.RemoteAccessState{CheckedAt: agora}}, "")
		if _, err := st.RetireMachine(ctx, "aaaa-0003", "t", "teste"); err != nil {
			t.Fatal(err)
		}
		got, err := st.RemoteAccessStates(ctx)
		if err != nil || len(got) != 1 || got["aaaa-0001"].ID != "123456789" || !got["aaaa-0001"].CheckedAt.Equal(agora) {
			t.Fatalf("estados: %+v %v", got, err)
		}
	}
	t.Run("memória", func(t *testing.T) {
		m := NewMemory()
		testar(t, m, func(id string) {
			_, _ = m.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id})
		})
	})
	t.Run("banco", func(t *testing.T) {
		pool := bancoDeTeste(t)
		if err := Migrate(ctx, pool, silencioso()); err != nil {
			t.Fatal(err)
		}
		pg := NewPostgres(pool)
		testar(t, pg, func(id string) {
			if _, err := pool.Exec(ctx, `INSERT INTO machines (id, last_seen_at) VALUES ($1, now())`, id); err != nil {
				t.Fatal(err)
			}
		})
	})
}
