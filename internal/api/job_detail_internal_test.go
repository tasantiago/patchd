package api

import (
	"slices"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
)

// A resposta de uma pergunta não aparece em JSON nas tarefas nem na linha do tempo.
func TestDetalheDoJobParaLer(t *testing.T) {
	for _, c := range [][3]string{
		{jobs.TypeQuery, `{"value":"nada fora do comum","extra":"3 item(ns)","items":[{"name":"x"}]}`, "nada fora do comum · 3 item(ns)"},
		{jobs.TypeQuery, `{"value":"ligado"}`, "ligado"},
		{jobs.TypeQuery, "sem permissão", "sem permissão"},
		{jobs.TypeQuery, "", ""},
		{jobs.TypeQuickFix, `{"value":"x"}`, `{"value":"x"}`},
	} {
		if g := jobDetail(c[0], c[1], true); g != c[2] {
			t.Errorf("%s %q: %q", c[0], c[1], g)
		}
	}
	if a, b := askedBy("pedido de ajuda nº 2"), askedBy("ana.souza"); a != "pelo pedido de ajuda nº 2" || b != "pedido por ana.souza" {
		t.Error(a, b)
	}
}

// Ordenar o inventário não quebra quando várias máquinas não têm o dado da coluna: o vazio vai para
// o fim, nas duas direções.
func TestOrdenarInventarioSemODado(t *testing.T) {
	sim, nao := true, false
	for _, col := range equipColumns {
		for _, desc := range []bool{false, true} {
			l := []equip{{Name: "a"}, {Name: "b", FWAdmin: &sim}, {Name: "c"}, {Name: "d", FWAdmin: &nao}, {Name: "e"}}
			sortEquip(l, col.Key, desc)
			if col.Key == "bios" && slices.ContainsFunc(l[:2], func(e equip) bool { return e.FWAdmin == nil }) {
				t.Errorf("bios, desc=%v: o vazio vem no fim", desc)
			}
		}
	}
}
