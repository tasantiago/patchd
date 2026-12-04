package store

import (
	"context"
	"io/fs"
	"path"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/tasantiago/patchd/internal/shield"
)

// As migrações 0085 e 0094 num banco com campanhas antigas: os prédios ganham ID a partir do
// patrimônio e dos vínculos antigos, sem apagar nada; depois, os grupos de implantação saem: a
// campanha antiga em aberto é cancelada (fica no histórico), o piloto do Shield por grupo vira
// o prédio ligado ao grupo e a missão de um grupo, ainda valendo, é cancelada.
func TestMigracaoDosPrediosComCampanhasAntigas(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	antes := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() >= "0085" {
			continue
		}
		b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
		antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
	}
	if err := migrate(ctx, pool, silencioso(), antes, "m"); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO campaigns (name, type, sources, rings, use_window, observe_sec, ttl_sec, state, created_by) VALUES ('antiga', 'rescan', '{}', '{0,1}', false, 3600, 3600, 'em_andamento', 't')`,
		`INSERT INTO asset_locations (tombo, building) VALUES ('1001', 'PREDIO A'), ('1002', 'PREDIO A'), ('2001', 'Predio a')`,
		`INSERT INTO building_rings (building, ring, updated_by) VALUES ('PREDIO VELHO', 3, 't')`,
		`INSERT INTO floor_locations (building, spec, name, updated_by) VALUES ('PREDIO A', 'regex:^10\.1\.', '1º andar', 't')`,
		`INSERT INTO shield_policies (body, created_by) VALUES ('{"enabled": true, "pilot_rings": [3]}', 't')`,
		`INSERT INTO shield_missions (title, scope, goal, ring, starts_at, ends_at, state, created_by)
			VALUES ('do grupo', 'coletiva', '{"percent": 50}', 3, now() - interval '1 day', now() + interval '9 days', 'publicada', 't'),
			       ('de todos', 'coletiva', '{"percent": 50}', NULL, now() - interval '1 day', now() + interval '9 days', 'publicada', 't')`,
	} {
		if _, err := pool.Exec(ctx, q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	pg := NewPostgres(pool)
	c, ok, err := pg.Campaign(ctx, 1)
	if err != nil || !ok || c.Scope != nil || c.Located() || c.Name != "antiga" || c.State != "cancelada" || !strings.Contains(c.Detail, "grupos de implantação") {
		t.Fatalf("campanha antiga: %+v %v", c, err)
	}
	bs, err := pg.Buildings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range bs {
		s := b.Name
		if !b.Present {
			s += " (ausente)"
		}
		got = append(got, s)
	}
	slices.Sort(got) // a ordem do banco depende da collation
	if strings.Join(got, "; ") != "PREDIO A; PREDIO VELHO (ausente); Predio a" {
		t.Fatalf("prédios: %v", got)
	}
	// O piloto do Shield: o grupo 3 era o PREDIO VELHO.
	var velho int64
	for _, b := range bs {
		if b.Name == "PREDIO VELHO" {
			velho = b.ID
		}
	}
	row, found, err := pg.ShieldPolicy(ctx)
	if err != nil || !found || row.CreatedBy != "migracao-0094" {
		t.Fatalf("política do Shield: %+v %v %v", row, found, err)
	}
	pol, err := shield.Parse(row.Body)
	if err != nil || !pol.Enabled || len(pol.PilotBuildings) != 1 || pol.PilotBuildings[0] != velho || strings.Contains(string(row.Body), "pilot_rings") {
		t.Fatalf("piloto do Shield: %s %v", row.Body, err)
	}
	ms, err := pg.ShieldMissions(ctx, 10)
	if err != nil || len(ms) != 2 {
		t.Fatalf("missões: %+v %v", ms, err)
	}
	for _, m := range ms {
		if want := map[string]string{"do grupo": "cancelada", "de todos": "publicada"}[m.Title]; m.State != want {
			t.Errorf("missão %q: %s, esperado %s", m.Title, m.State, want)
		}
	}
	for _, q := range []string{`SELECT 1 FROM building_rings`, `SELECT ring FROM machines`, `SELECT rings FROM campaigns`} {
		if _, err := pool.Exec(ctx, q); err == nil {
			t.Errorf("%s: ainda existe", q)
		}
	}
}

// A 0094 com a política do Shield como o servidor a grava: sem piloto, "pilot_rings" vem null
// (ou nem vem, ou vem num formato estranho). A migração não pode falhar por isso; a política
// fica como estava (nenhuma versão nova) e o que não é número de grupo é ignorado.
func TestMigracao0094ComPilotoSemGrupos(t *testing.T) {
	for nome, c := range map[string]struct {
		body   string
		nova   bool
		ligado bool
	}{
		"null":             {`{"enabled": true, "pilot_rings": null}`, false, true},
		"sem a chave":      {`{"enabled": true}`, false, true},
		"lista vazia":      {`{"enabled": true, "pilot_rings": []}`, false, true},
		"número solto":     {`{"enabled": true, "pilot_rings": 3}`, false, true},
		"texto":            {`{"enabled": true, "pilot_rings": "3"}`, false, true},
		"lista com lixo":   {`{"enabled": true, "pilot_rings": ["x", null, {"a": 1}, 3.5]}`, true, false},
		"lista com grupos": {`{"enabled": true, "pilot_rings": [3, "3", 7]}`, true, true},
	} {
		t.Run(nome, func(t *testing.T) {
			pool := bancoDeTeste(t)
			ctx := context.Background()
			antes := fstest.MapFS{}
			entries, err := fs.ReadDir(migrationFiles, "migrations")
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				if e.Name() >= "0094" {
					continue
				}
				b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
				antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
			}
			if err := migrate(ctx, pool, silencioso(), antes, "m"); err != nil {
				t.Fatal(err)
			}
			for _, q := range []string{
				`INSERT INTO buildings (name) VALUES ('PREDIO TESTE')`,
				`INSERT INTO building_rings (building, ring, updated_by) VALUES ('PREDIO TESTE', 3, 't')`,
				`INSERT INTO shield_policies (body, created_by) VALUES ('` + c.body + `', 't')`,
			} {
				if _, err := pool.Exec(ctx, q); err != nil {
					t.Fatalf("%s: %v", q, err)
				}
			}
			if err := Migrate(ctx, pool, silencioso()); err != nil {
				t.Fatal(err)
			}
			row, found, err := NewPostgres(pool).ShieldPolicy(ctx)
			if err != nil || !found || (row.CreatedBy == "migracao-0094") != c.nova {
				t.Fatalf("política: %s por %s %v %v", row.Body, row.CreatedBy, found, err)
			}
			if c.nova {
				pol, err := shield.Parse(row.Body)
				if err != nil || pol.Enabled != c.ligado || (c.ligado && len(pol.PilotBuildings) != 1) {
					t.Fatalf("piloto: %s %v", row.Body, err)
				}
			}
		})
	}
}

// O banco que aplicou a primeira versão da 0094 (onde ela passou) sobe com a corrigida; um
// checksum qualquer continua barrado.
func TestChecksumDaMigracaoCorrigida(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		sum string
		ok  bool
	}{{replacedChecksums[94][0], true}, {strings.Repeat("0", 64), false}} {
		if _, err := pool.Exec(ctx, `UPDATE schema_migrations SET checksum = $1 WHERE version = 94`, c.sum); err != nil {
			t.Fatal(err)
		}
		if err := Migrate(ctx, pool, silencioso()); (err == nil) != c.ok {
			t.Errorf("checksum %s: %v", c.sum[:8], err)
		}
	}
}
