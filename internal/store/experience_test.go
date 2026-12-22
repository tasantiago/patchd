package store

import (
	"context"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func testarExperiencia(t *testing.T, st interface {
	SaveExperience(ctx context.Context, m MachineExperience) error
	Experiences(ctx context.Context, since time.Time) ([]MachineExperience, error)
	RetireMachine(ctx context.Context, id, reason, by string) (bool, error)
}, registra func(string)) {
	ctx, agora := t.Context(), time.Now().UTC().Truncate(time.Second)
	registra("exp-a")
	registra("exp-b")
	x := protocol.Experience{CollectedAt: agora, Boot: &protocol.DiagBoot{Seconds: 200, Typical: 180, Samples: 4, Last: agora},
		Crashes: []protocol.DiagCrash{{Kind: protocol.DiagCrashApp, Name: "a\x00b.exe", Version: "1.2", Count: 2, Last: agora}}}
	salva := func(id string, x protocol.Experience, at time.Time) {
		t.Helper()
		if err := st.SaveExperience(ctx, MachineExperience{MachineID: id, Data: x, SeenAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	salva("exp-a", x, agora)
	salva("exp-b", protocol.Experience{CollectedAt: agora}, agora.Add(-time.Hour))
	l, err := st.Experiences(ctx, agora.Add(-2*time.Hour))
	if err != nil || len(l) != 2 || l[0].Data.Boot.Typical != 180 || l[0].Data.Crashes[0].Name != "a\ufffdb.exe" || l[1].Data.Boot != nil || !l[0].SeenAt.Equal(agora) {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := st.Experiences(ctx, agora); len(l) != 1 {
		t.Errorf("só as novas: %d", len(l))
	}
	x.Boot = nil // a leitura seguinte vale inteira
	salva("exp-a", x, agora.Add(time.Hour))
	if l, _ := st.Experiences(ctx, agora); len(l) != 1 || l[0].Data.Boot != nil || !l[0].SeenAt.Equal(agora.Add(time.Hour)) {
		t.Errorf("a nova não substituiu: %+v", l)
	}
	if ok, err := st.RetireMachine(ctx, "exp-a", "saiu", "ana"); err != nil || !ok {
		t.Fatal(err)
	}
	if l, _ := st.Experiences(ctx, agora); len(l) != 0 {
		t.Errorf("a aposentada aparece: %+v", l)
	}
}

func TestExperienciaMemoria(t *testing.T) {
	st := NewMemory()
	testarExperiencia(t, st, registraMaquinas(t, st))
}

func TestExperienciaPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(t.Context(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarExperiencia(t, st, registraMaquinas(t, st))
}
