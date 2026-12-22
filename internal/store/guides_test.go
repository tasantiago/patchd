package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/helpdesk"
)

type contratoGuias interface {
	HelpGuides(ctx context.Context) ([]helpdesk.Guide, error)
	HelpGuideCount(ctx context.Context) (int, error)
	SaveHelpGuide(ctx context.Context, g helpdesk.Guide) (int64, error)
	DeleteHelpGuide(ctx context.Context, id int64) (bool, error)
	VoteHelpGuide(ctx context.Context, id int64, account string, helped bool, at time.Time) (bool, error)
	HelpGuideVotes(ctx context.Context, account string) (map[int64]bool, error)
}

// Título único, um voto por conta (o segundo troca), e o texto novo zera os votos.
func testarGuias(t *testing.T, st contratoGuias) {
	ctx := context.Background()
	agora := time.Now().UTC().Truncate(time.Microsecond)
	grava := func(g helpdesk.Guide) int64 {
		t.Helper()
		g.UpdatedAt, g.By, g.Category = agora, "ana", "impressora"
		id, err := st.SaveHelpGuide(ctx, g)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	a, b := grava(helpdesk.Guide{Title: "senha", Text: "um\x00"}), grava(helpdesk.Guide{Title: "Impressora", Text: "dois"})
	if n, err := st.HelpGuideCount(ctx); n != 2 || err != nil {
		t.Errorf("%d %v", n, err)
	}
	if _, err := st.SaveHelpGuide(ctx, helpdesk.Guide{Title: "SENHA", Text: "x", UpdatedAt: agora}); !errors.Is(err, ErrGuideExists) {
		t.Errorf("título repetido: %v", err)
	}
	if _, err := st.SaveHelpGuide(ctx, helpdesk.Guide{ID: b, Title: "Senha", Text: "x", UpdatedAt: agora}); !errors.Is(err, ErrGuideExists) {
		t.Errorf("mudar para um repetido: %v", err)
	}
	if _, err := st.SaveHelpGuide(ctx, helpdesk.Guide{ID: 999, Title: "z", Text: "x", UpdatedAt: agora}); !errors.Is(err, ErrGuideGone) {
		t.Errorf("inexistente: %v", err)
	}
	vota := func(id int64, conta string, sim bool) bool {
		t.Helper()
		ok, err := st.VoteHelpGuide(ctx, id, conta, sim, agora)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	vota(a, `EXEMPLO\ana`, false)
	vota(a, `exemplo\ANA`, true)
	vota(a, `EXEMPLO\bia`, false)
	if vota(999, "x", true) {
		t.Error("voto em guia que não existe")
	}
	l, err := st.HelpGuides(ctx)
	if err != nil || len(l) != 2 || l[0].ID != b || l[1].Text != "um\uFFFD" || l[1].Helped != 1 || l[1].Failed != 1 || !l[1].UpdatedAt.Equal(agora) || l[1].By != "ana" {
		t.Fatalf("%+v %v", l, err)
	}
	if v, err := st.HelpGuideVotes(ctx, `EXEMPLO\ana`); err != nil || len(v) != 1 || !v[a] {
		t.Errorf("%v %v", v, err)
	}
	grava(helpdesk.Guide{ID: a, Title: "Senha vencida", Text: l[1].Text})
	if l, _ = st.HelpGuides(ctx); l[1].Helped != 1 || l[1].Title != "Senha vencida" {
		t.Errorf("só o título: os votos ficam: %+v", l)
	}
	grava(helpdesk.Guide{ID: a, Title: "Senha vencida", Text: "outro"})
	if l, _ = st.HelpGuides(ctx); l[1].Helped+l[1].Failed != 0 {
		t.Errorf("texto novo, votos novos: %+v", l)
	}
	vota(a, "bia", true)
	if ok, err := st.DeleteHelpGuide(ctx, a); !ok || err != nil {
		t.Error("apagar", err)
	}
	if ok, _ := st.DeleteHelpGuide(ctx, a); ok {
		t.Error("de novo")
	}
	if v, _ := st.HelpGuideVotes(ctx, "bia"); len(v) != 0 {
		t.Error("os votos saem com o guia")
	}
}

func TestGuiasMemoria(t *testing.T) { testarGuias(t, NewMemory()) }

func TestGuiasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarGuias(t, NewPostgres(pool))
}
