package store

import (
	"context"
	"io/fs"
	"os"
	"path"
	"testing"
	"testing/fstest"

	"github.com/jackc/pgx/v5/pgxpool"
)

// deploy/contagens.sql (a conferência das cópias do banco: backup.sh e restaurar.sh) roda no
// esquema de agora e num antigo: uma tabela que não existe na versão da cópia (a 0094 apagou
// maintenance_windows; os prédios só existem desde a 0085) não pode quebrar a conferência.
func TestContagensDaCopiaDoBanco(t *testing.T) {
	sql, err := os.ReadFile("../../deploy/contagens.sql")
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	contagens := func(pool *pgxpool.Pool) map[string]int64 {
		t.Helper()
		rows, err := pool.Query(ctx, string(sql))
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]int64{}
		for rows.Next() {
			var item string
			var n int64
			if err := rows.Scan(&item, &n); err != nil {
				t.Fatal(err)
			}
			out[item] = n
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("contagens.sql: %v", err)
		}
		return out
	}

	atual := bancoDeTeste(t)
	if err := Migrate(ctx, atual, silencioso()); err != nil {
		t.Fatal(err)
	}
	if _, err := atual.Exec(ctx, `INSERT INTO buildings (name) VALUES ('PREDIO TESTE')`); err != nil {
		t.Fatal(err)
	}
	got := contagens(atual)
	for _, item := range []string{"versao_do_banco", "maquinas_ativas", "maquinas_aposentadas", "inventarios", "buscas", "jobs",
		"campanhas", "predios", "tokens_de_registro", "usuarios_locais"} {
		if _, ok := got[item]; !ok {
			t.Errorf("sem %s: %v", item, got)
		}
	}
	if got["versao_do_banco"] != int64(SchemaVersion()) || got["predios"] != 1 {
		t.Errorf("esquema atual: %v", got)
	}

	// Um esquema antigo (antes dos prédios, 0085): a linha da tabela que não existe some.
	antigo := bancoDeTeste(t)
	antes := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "0085" {
			b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
			antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	if err := migrate(ctx, antigo, silencioso(), antes, "m"); err != nil {
		t.Fatal(err)
	}
	old := contagens(antigo)
	if _, ok := old["predios"]; ok || old["versao_do_banco"] != 84 || len(old) != len(got)-1 {
		t.Errorf("esquema antigo: %v", old)
	}
}
