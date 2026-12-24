package store

import (
	"context"
	"encoding/json"
	"io/fs"
	"path"
	"testing"
	"testing/fstest"
	"time"
)

type contratoTGPosts interface {
	SaveTelegramPost(ctx context.Context, t TelegramPost) error
	TelegramPosts(ctx context.Context) ([]TelegramPost, error)
	DeleteTelegramPost(ctx context.Context, chatID, messageID int64) error
}

// As mensagens do canal com botão: a mais nova primeiro, a mudança só do conteúdo, e a remoção.
func testarTGPosts(t *testing.T, st contratoTGPosts) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	if l, err := st.TelegramPosts(ctx); err != nil || len(l) != 0 {
		t.Fatalf("vazio: %v %v", l, err)
	}
	guarda := func(p TelegramPost) {
		t.Helper()
		if err := st.SaveTelegramPost(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	guarda(TelegramPost{ChatID: -1001, MessageID: 7, Kind: "aprovacoes", PostedAt: agora.Add(-time.Hour), UpdatedAt: agora.Add(-time.Hour), Items: json.RawMessage(`{"text": "um"}`)})
	guarda(TelegramPost{ChatID: -1001, MessageID: 9, Kind: "resumo", PostedAt: agora, UpdatedAt: agora})
	guarda(TelegramPost{ChatID: -1002, MessageID: 7, Kind: "resumo", PostedAt: agora.Add(-2 * time.Hour), UpdatedAt: agora})
	guarda(TelegramPost{ChatID: -1001, MessageID: 7, Kind: "outro", PostedAt: agora, UpdatedAt: agora, Items: json.RawMessage(`{"text": "dois"}`)})
	l, err := st.TelegramPosts(ctx)
	if err != nil || len(l) != 3 || l[0].MessageID != 9 || l[1].MessageID != 7 || l[2].ChatID != -1002 {
		t.Fatalf("%+v %v", l, err)
	}
	var d struct{ Text string }
	if p := l[1]; p.Kind != "aprovacoes" || !p.PostedAt.Equal(agora.Add(-time.Hour)) || !p.UpdatedAt.Equal(agora) || json.Unmarshal(p.Items, &d) != nil || d.Text != "dois" {
		t.Errorf("mudada: %+v %s", p, p.Items)
	}
	if string(l[0].Items) != "[]" {
		t.Errorf("sem conteúdo: %s", l[0].Items)
	}
	for _, id := range []int64{9, 9, 1234} {
		if err := st.DeleteTelegramPost(ctx, -1001, id); err != nil {
			t.Fatal(err)
		}
	}
	if l, _ := st.TelegramPosts(ctx); len(l) != 2 || l[0].MessageID != 7 {
		t.Errorf("depois de apagar: %+v", l)
	}
	for i := range int64(maxTelegramPosts + 5) { // só as mais novas
		guarda(TelegramPost{ChatID: -1003, MessageID: i + 1, Kind: "resumo", PostedAt: agora.Add(time.Duration(i+1) * time.Second), UpdatedAt: agora})
	}
	if l, _ := st.TelegramPosts(ctx); len(l) != maxTelegramPosts || l[0].MessageID != maxTelegramPosts+5 {
		t.Errorf("%d mensagens, a primeira %d", len(l), l[0].MessageID)
	}
}

func TestTGPostsMemoria(t *testing.T) { testarTGPosts(t, NewMemory()) }

func TestTGPostsPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarTGPosts(t, NewPostgres(pool))
}

// A migração 0141 põe o aviso novo na lista de quem escolheu os avisos do canal pela tela, uma vez, e em mais nada.
func TestMigracaoDoAvisoDeQuemAprovou(t *testing.T) {
	ctx := context.Background()
	antes := fstest.MapFS{}
	entries, err := fs.ReadDir(migrationFiles, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() < "0141" {
			b, _ := fs.ReadFile(migrationFiles, path.Join("migrations", e.Name()))
			antes["m/"+e.Name()] = &fstest.MapFile{Data: b}
		}
	}
	for valor, quer := range map[string]string{
		"pedidos,campanhas":     "pedidos,campanhas,aprovacoes",
		"pedidos, aprovacoes":   "pedidos, aprovacoes",
		"aprovacoes,sistemas":   "aprovacoes,sistemas",
		"pedidos,aprovacoes-de": "pedidos,aprovacoes-de,aprovacoes",
	} {
		pool := bancoDeTeste(t)
		if err := migrate(ctx, pool, silencioso(), antes, "m"); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO settings (key, value) VALUES ('PATCHD_TELEGRAM_EVENTS', $1), ('PATCHD_NOTIFY_EVENTS', 'pedidos')`, valor); err != nil {
			t.Fatal(err)
		}
		if err := Migrate(ctx, pool, silencioso()); err != nil {
			t.Fatal(err)
		}
		var canal, email string
		if err := pool.QueryRow(ctx, `SELECT (SELECT value FROM settings WHERE key = 'PATCHD_TELEGRAM_EVENTS'), (SELECT value FROM settings WHERE key = 'PATCHD_NOTIFY_EVENTS')`).Scan(&canal, &email); err != nil {
			t.Fatal(err)
		}
		if canal != quer || email != "pedidos" {
			t.Errorf("%q: canal %q, e-mail %q", valor, canal, email)
		}
	}
}
