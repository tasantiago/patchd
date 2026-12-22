package store

import (
	"context"
	"testing"
	"time"
)

type contratoAvisosTI interface {
	AddUserNotice(ctx context.Context, n UserNotice) (int64, error)
	ActiveUserNotices(ctx context.Context, now time.Time) ([]UserNotice, error)
	UserNotices(ctx context.Context, limit int) ([]UserNotice, error)
	EndUserNotice(ctx context.Context, id int64, by string, at time.Time) (bool, error)
}

// O aviso vale até a hora marcada ou até alguém encerrar, uma vez; os vencidos ficam na lista.
func testarAvisosTI(t *testing.T, st contratoAvisosTI) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	poe := func(texto, predio string, horas int) int64 {
		t.Helper()
		id, err := st.AddUserNotice(ctx, UserNotice{Text: texto, Level: "atencao", Building: predio, CreatedAt: agora, CreatedBy: "ana", Until: agora.Add(time.Duration(horas) * time.Hour)})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := poe("a rede\x00 caiu\nvolta às 14h", "ANEXO I", 1), poe("impressão fora", "", 4)
	l, err := st.ActiveUserNotices(ctx, agora)
	if err != nil || len(l) != 2 || l[0].ID != b || l[1].Text != "a rede\uFFFD caiu\nvolta às 14h" || l[1].Building != "ANEXO I" || !l[1].Until.Equal(agora.Add(time.Hour)) || !l[1].CreatedAt.Equal(agora) {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := st.ActiveUserNotices(ctx, agora.Add(time.Hour)); len(l) != 1 || l[0].ID != b {
		t.Errorf("no minuto de vencer: %+v", l)
	}
	if ok, _ := st.EndUserNotice(ctx, a, "bia", agora.Add(2*time.Hour)); ok {
		t.Error("vencido não se encerra")
	}
	if ok, err := st.EndUserNotice(ctx, b, "bia", agora.Add(time.Minute)); !ok || err != nil {
		t.Error("encerrar", err)
	}
	if ok, _ := st.EndUserNotice(ctx, b, "caio", agora.Add(time.Minute)); ok {
		t.Error("de novo")
	}
	if ok, _ := st.EndUserNotice(ctx, 999, "caio", agora); ok {
		t.Error("inexistente")
	}
	if l, _ := st.ActiveUserNotices(ctx, agora.Add(2*time.Minute)); len(l) != 1 || l[0].ID != a {
		t.Errorf("encerrado: %+v", l)
	}
	if l, _ := st.UserNotices(ctx, 1); len(l) != 1 || l[0].ID != b || l[0].EndedBy != "bia" || l[0].EndedAt == nil || l[0].Active(agora) {
		t.Errorf("histórico: %+v", l)
	}
}

func TestAvisosTIMemoria(t *testing.T) { testarAvisosTI(t, NewMemory()) }

func TestAvisosTIPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarAvisosTI(t, st)
	// A retenção leva os vencidos no prazo dos jobs.
	r := Retention{History: 90 * 24 * time.Hour, Jobs: 100 * 24 * time.Hour}
	if res, err := st.Prune(context.Background(), r, time.Now().Add(99*24*time.Hour), false); err != nil || res.Help != 0 {
		t.Errorf("antes do prazo: %+v %v", res, err)
	}
	if res, err := st.Prune(context.Background(), r, time.Now().Add(101*24*time.Hour), false); err != nil || res.Help != 2 {
		t.Errorf("depois: %+v %v", res, err)
	}
}
