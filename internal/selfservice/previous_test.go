package selfservice

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

func TestComputadorAnterior(t *testing.T) {
	agora := time.Date(2026, 12, 22, 15, 0, 0, 0, time.UTC)
	dia := func(n int) time.Time { return agora.Truncate(24*time.Hour).AddDate(0, 0, -n) }
	uso := func(id string, dias, top, primeiro, ultimo int) store.MachinePerson {
		return store.MachinePerson{MachineID: id, Days: dias, Top: top, First: dia(primeiro), Last: dia(ultimo)}
	}
	novo := uso("novo", 3, 3, 3, 0)
	for _, c := range []struct {
		nome string
		list []store.MachinePerson
		quer string
	}{
		{"trocou de computador", []store.MachinePerson{novo, uso("velho", 90, 90, 150, 4)}, "velho"},
		{"primeiro dia, antes do check-in", []store.MachinePerson{uso("velho", 90, 90, 150, 1)}, "velho"},
		{"continua usando os dois", []store.MachinePerson{novo, uso("velho", 90, 90, 150, 0)}, "velho"},
		{"só este", []store.MachinePerson{novo}, ""},
		{"este já não é novo", []store.MachinePerson{uso("novo", 40, 40, 60, 0), uso("velho", 90, 90, 150, 61)}, ""},
		{"o outro era de todos: outra pessoa usou mais", []store.MachinePerson{novo, uso("sala", 20, 25, 150, 4)}, ""},
		{"só passou por ele", []store.MachinePerson{novo, uso("recepcao", 2, 2, 100, 90)}, ""},
		{"faz muito tempo", []store.MachinePerson{novo, uso("velho", 90, 90, 175, 80)}, ""},
		{"o outro é mais novo que este", []store.MachinePerson{novo, uso("outro", 5, 5, 2, 0)}, ""},
		{"o mais recente dos dois", []store.MachinePerson{novo, uso("b", 10, 10, 30, 4), uso("a", 90, 90, 170, 31)}, "b"},
	} {
		g, ok := Previous(c.list, "novo", agora)
		if ok != (c.quer != "") || g.MachineID != c.quer {
			t.Errorf("%s: %q, quer %q", c.nome, g.MachineID, c.quer)
		}
	}
}
