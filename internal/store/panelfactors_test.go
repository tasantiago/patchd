package store

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/panel"
)

type contratoFator interface {
	PanelFactor(ctx context.Context, source, username string) (PanelFactor, bool, error)
	PanelFactors(ctx context.Context) ([]PanelFactor, error)
	SavePanelFactor(ctx context.Context, f PanelFactor) error
	SetPanelFactorCodes(ctx context.Context, source, username string, codes []string) (bool, error)
	UsePanelFactorStep(ctx context.Context, source, username string, step int64, at time.Time) (bool, error)
	UsePanelFactorCode(ctx context.Context, source, username, hash string, at time.Time) (int, bool, error)
	DeletePanelFactor(ctx context.Context, source, username string) (bool, error)
	CreatePanelUser(ctx context.Context, u panel.User) error
	DeletePanelUser(ctx context.Context, name string) (bool, error)
	NewTelegramCode(ctx context.Context, source, username, codeHash string, expires, now time.Time) error
	ConsumeTelegramCode(ctx context.Context, codeHash string, id int64, name string, now time.Time) (TelegramLink, error)
	TelegramLinks(ctx context.Context) ([]TelegramLink, error)
}

func testarSegundoFator(t *testing.T, st contratoFator) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	quer := func(what string, got, want bool, err error) {
		t.Helper()
		if err != nil || got != want {
			t.Errorf("%s: %v %v, quero %v", what, got, err, want)
		}
	}
	salva := func(source, user string) {
		t.Helper()
		if err := st.SavePanelFactor(ctx, PanelFactor{Source: source, Username: user, Secret: []byte{1, 2}, Codes: []string{"a", "b"}, EnabledAt: agora, LastStep: 100}); err != nil {
			t.Fatal(err)
		}
	}
	_, ok, err := st.PanelFactor(ctx, "local", "ana")
	quer("sem cadastro", ok, false, err)
	ok, err = st.UsePanelFactorStep(ctx, "local", "ana", 200, agora)
	quer("passo sem cadastro", ok, false, err)
	salva("local", "ana")
	salva("ad", "ana")
	for _, c := range []struct {
		step int64
		ok   bool
	}{{100, false}, {99, false}, {101, true}, {101, false}, {105, true}, {102, false}} {
		ok, err = st.UsePanelFactorStep(ctx, "local", "ana", c.step, agora)
		quer("passo", ok, c.ok, err)
	}
	// Um código de reserva entra uma vez, mesmo com dois pedidos ao mesmo tempo.
	var usos atomic.Int32
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, ok, err := st.UsePanelFactorCode(ctx, "local", "ana", "a", agora); err == nil && ok {
				usos.Add(1)
			}
		})
	}
	wg.Wait()
	if usos.Load() != 1 {
		t.Errorf("o código de reserva entrou %d vezes", usos.Load())
	}
	left, ok, err := st.UsePanelFactorCode(ctx, "local", "ana", "b", agora)
	if quer("o outro", ok, true, err); left != 0 {
		t.Errorf("restam %d", left)
	}
	if f, _, _ := st.PanelFactor(ctx, "ad", "ana"); len(f.Codes) != 2 || f.LastStep != 100 || f.UsedAt != nil {
		t.Errorf("mexeu na conta de outra origem: %+v", f)
	}
	ok, err = st.SetPanelFactorCodes(ctx, "local", "ana", []string{"c"})
	quer("códigos novos", ok, true, err)
	if f, _, _ := st.PanelFactor(ctx, "local", "ana"); len(f.Codes) != 1 || f.LastStep != 105 || f.UsedAt == nil || string(f.Secret) != "\x01\x02" {
		t.Errorf("%+v", f)
	}
	// A conta local apagada leva o segundo fator: a próxima com o nome é de outra pessoa.
	if err := st.CreatePanelUser(ctx, panel.User{Name: "ana", Role: panel.RoleAdmin, PasswordHash: "x"}); err != nil {
		t.Fatal(err)
	}
	_ = st.NewTelegramCode(ctx, "local", "ana", "hash-do-codigo", agora.Add(time.Minute), agora)
	_ = st.NewTelegramCode(ctx, "ad", "ana", "hash-do-codigo-do-ad", agora.Add(time.Minute), agora)
	if _, err := st.ConsumeTelegramCode(ctx, "hash-do-codigo", 77, "Ana", agora); err != nil {
		t.Fatal(err)
	}
	ok, err = st.DeletePanelUser(ctx, "ana")
	quer("apagar a conta", ok, true, err)
	if l, err := st.PanelFactors(ctx); err != nil || len(l) != 1 || l[0].Source != "ad" {
		t.Errorf("%+v %v", l, err)
	}
	if l, err := st.TelegramLinks(ctx); err != nil || len(l) != 1 || l[0].Source != "ad" {
		t.Errorf("o robô continuou vinculado à conta apagada: %+v %v", l, err)
	}
	ok, err = st.DeletePanelFactor(ctx, "ad", "ana")
	quer("remover", ok, true, err)
	ok, err = st.DeletePanelFactor(ctx, "ad", "ana")
	quer("remover de novo", ok, false, err)
}

func TestSegundoFatorMemoria(t *testing.T) { testarSegundoFator(t, NewMemory()) }

func TestSegundoFatorPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarSegundoFator(t, NewPostgres(pool))
}
