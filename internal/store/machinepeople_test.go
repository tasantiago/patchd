package store

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

type contratoPessoas interface {
	SaveInventory(ctx context.Context, id string, rep protocol.InventoryReport) (bool, error)
	NoteMachinePeople(ctx context.Context, machineID string, people []PersonSeen, now time.Time) error
	People(ctx context.Context) ([]Person, error)
	MachinesOfAccount(ctx context.Context, account string) ([]MachinePerson, error)
	MergeMachines(ctx context.Context, source, target, reason string, e AuditEvent) error
}

// Um dia conta uma vez; quem mais usou o computador aparece no Top; a mesclagem soma os dias.
func testarPessoas(t *testing.T, st contratoPessoas) {
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	for _, id := range []string{"pe-a", "pe-b", "pe-c", "pe-a2"} {
		if _, err := st.SaveInventory(ctx, id, protocol.InventoryReport{SchemaVersion: 1, Hash: id}); err != nil {
			t.Fatal(err)
		}
	}
	nota := func(id string, dia int, contas ...string) {
		t.Helper()
		var l []PersonSeen
		for _, c := range contas { // "conta=Nome"
			conta, nome, _ := strings.Cut(c, "=")
			l = append(l, PersonSeen{conta, nome})
		}
		if err := st.NoteMachinePeople(ctx, id, l, base.AddDate(0, 0, dia)); err != nil {
			t.Fatal(err)
		}
	}
	for d := range 6 {
		nota("pe-a", d, `exemplo\ana`)
		nota("pe-a", d, `exemplo\ana`)
	}
	nota("pe-a", 2, `exemplo\bia`)
	nota("pe-a", 1, `exemplo\bia`) // o relógio voltou: não conta de novo
	nota("pe-b", 7, `exemplo\ana`, `exemplo\bia`)
	l, err := st.MachinesOfAccount(ctx, `EXEMPLO\Ana`)
	if err != nil || len(l) != 2 || l[0].MachineID != "pe-b" || l[1].Days != 6 || l[1].Top != 6 || !l[1].First.Equal(base.Truncate(24*time.Hour)) || !l[1].Last.Equal(base.AddDate(0, 0, 5).Truncate(24*time.Hour)) {
		t.Fatalf("%+v %v", l, err)
	}
	if l, _ := st.MachinesOfAccount(ctx, `exemplo\bia`); len(l) != 2 || l[1].Days != 1 || l[1].Top != 6 {
		t.Errorf("%+v", l)
	}
	if l, _ := st.MachinesOfAccount(ctx, `exemplo\caio`); len(l) != 0 {
		t.Errorf("%+v", l)
	}
	// O nome: vazio não apaga o que se sabe, o novo entra no mesmo dia, sem contar o dia de novo, e vale o do
	// uso mais recente.
	nota("pe-a", 5, `exemplo\ana=Ana Souza`)
	nota("pe-b", 7, `exemplo\ana=Ana Souza Lima`)
	nota("pe-b", 7, `exemplo\ana`)
	pessoas := func() string {
		t.Helper()
		l, err := st.People(ctx)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range l {
			if strings.HasPrefix(p.Account, `exemplo\`) {
				out = append(out, fmt.Sprintf("%s=%s:%d:%s", strings.TrimPrefix(p.Account, `exemplo\`), p.Name, p.Machines, p.Last.Format("02")))
			}
		}
		return strings.Join(out, " ")
	}
	if s := pessoas(); s != "ana=Ana Souza Lima:2:08 bia=:2:08" {
		t.Errorf("pessoas: %s", s)
	}
	if l, _ := st.MachinesOfAccount(ctx, `exemplo\ana`); len(l) != 2 || l[1].Days != 6 {
		t.Errorf("o nome não soma dias: %+v", l)
	}
	nota("pe-c", 8, `exemplo\ana`)
	if err := st.MergeMachines(ctx, "pe-a", "pe-c", "Agente reinstalado no mesmo equipamento", AuditEvent{Username: "teste", Source: "painel", At: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	l, _ = st.MachinesOfAccount(ctx, `exemplo\ana`)
	if len(l) != 2 || l[0].MachineID != "pe-c" || l[0].Days != 7 || !l[0].First.Equal(base.Truncate(24*time.Hour)) {
		t.Errorf("mesclado: %+v", l)
	}
	if l, _ := st.MachinesOfAccount(ctx, `exemplo\bia`); len(l) != 2 || l[1].MachineID != "pe-c" || l[1].Days != 1 {
		t.Errorf("mesclado, sem linha no novo: %+v", l)
	}
	if s := pessoas(); s != "ana=Ana Souza:2:09 bia=:2:08" { // o registro incorporado traz o nome para onde faltava
		t.Errorf("pessoas, mesclado: %s", s)
	}
	nota("pe-a2", 1, `exemplo\caio=`+strings.Repeat("ç", 500))
	if s := pessoas(); !strings.Contains(s, "caio="+strings.Repeat("ç", 200)+":1") {
		t.Errorf("nome enorme: %s", s)
	}
}

func TestPessoasMemoria(t *testing.T) { testarPessoas(t, NewMemory()) }

func TestPessoasPostgres(t *testing.T) {
	pool := bancoDeTeste(t)
	ctx := context.Background()
	if err := Migrate(ctx, pool, silencioso()); err != nil {
		t.Fatal(err)
	}
	st := NewPostgres(pool)
	testarPessoas(t, st)
	// A retenção: 180 dias sem uso.
	res, err := st.Prune(ctx, Retention{History: 90 * 24 * time.Hour}, time.Date(2026, 12, 7, 1, 0, 0, 0, time.UTC).Add(PeopleRetention), false)
	if err != nil || res.Help != 2 {
		t.Errorf("retenção: %+v %v", res, err)
	}
	if l, _ := st.MachinesOfAccount(ctx, `exemplo\ana`); len(l) != 2 {
		t.Errorf("os usados depois ficam: %+v", l)
	}
}
