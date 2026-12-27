package store

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoGrupos interface {
	SaveInventory(context.Context, string, protocol.InventoryReport) (bool, error)
	StandardizationPolicies(context.Context) ([]StandardizationPolicy, error)
	SaveStandardizationPolicy(context.Context, StandardizationPolicy) (int64, error)
	JoinStandardization(ctx context.Context, machine string, policies []int64, by string) ([]string, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

// Entrar nos grupos quando o computador volta formatado, e seguir neles quando o registro antigo é incorporado ao novo.
func testarGruposDoSetor(t *testing.T, st contratoGrupos) {
	t.Helper()
	ctx := context.Background()
	for _, m := range []string{"pc-velho", "pc-novo", "outro"} {
		if _, err := st.SaveInventory(ctx, m, inv(m, "1")); err != nil {
			t.Fatal(err)
		}
	}
	cria := func(p StandardizationPolicy) int64 {
		t.Helper()
		p.Apps, p.UpdatedBy = []string{"7zip"}, "ana"
		id, err := st.SaveStandardizationPolicy(ctx, p)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	fin := cria(StandardizationPolicy{Name: "Financeiro", Enabled: true, Machines: []string{"pc-velho", "outro"}})
	rh := cria(StandardizationPolicy{Name: "RH", Enabled: true, ADGroups: []string{"GG_RH"}})
	todos := cria(StandardizationPolicy{Name: "Todos", Enabled: true, AllMachines: true})
	rascunho := cria(StandardizationPolicy{Name: "Rascunho", Machines: []string{"outro"}})
	le := func(id int64) StandardizationPolicy {
		t.Helper()
		l, err := st.StandardizationPolicies(ctx)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(l, func(p StandardizationPolicy) bool { return p.ID == id })
		slices.Sort(l[i].Machines)
		return l[i]
	}
	todosOs := []int64{fin, rh, todos, rascunho, 999}
	for vez, quer := range [][]string{{"Financeiro", "RH"}, nil} {
		if n, err := st.JoinStandardization(ctx, "pc-novo", todosOs, "padronizacao"); err != nil || !slices.Equal(n, quer) {
			t.Errorf("vez %d: %v %v, quero %v", vez, n, err, quer)
		}
	}
	if n, err := st.JoinStandardization(ctx, "pc-novo", nil, "x"); err != nil || len(n) != 0 {
		t.Errorf("sem grupo: %v %v", n, err)
	}
	if p := le(fin); !slices.Equal(p.Machines, []string{"outro", "pc-novo", "pc-velho"}) || p.Revision != 2 || p.UpdatedBy != "padronizacao" || p.Name != "Financeiro" || !p.Enabled {
		t.Errorf("Financeiro: %+v", p)
	}
	if p := le(rh); !slices.Equal(p.Machines, []string{"pc-novo"}) || len(p.ADGroups) != 1 {
		t.Errorf("RH: %+v", p)
	}
	if p := le(todos); len(p.Machines) != 0 || p.Revision != 1 {
		t.Errorf("o básico mudou: %+v", p)
	}
	if err := st.MergeMachines(ctx, "pc-velho", "pc-novo", "o mesmo equipamento", AuditEvent{Username: "ana", At: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if p := le(fin); !slices.Equal(p.Machines, []string{"outro", "pc-novo"}) {
		t.Errorf("depois da mescla: %+v", p)
	}
	if p := le(rascunho); !slices.Equal(p.Machines, []string{"outro"}) || p.Revision != 1 {
		t.Errorf("a mescla mexeu em quem não tinha o computador: %+v", p)
	}
}

func TestGruposDoSetorMemoria(t *testing.T) { testarGruposDoSetor(t, NewMemory()) }

func TestGruposDoSetorPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	if err := Migrate(context.Background(), pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	testarGruposDoSetor(t, NewPostgres(pool))
}
