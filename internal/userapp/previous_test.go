package userapp

import (
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestComputadorAnteriorNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	app := ""
	for _, it := range loja.Catalog.Items {
		if it.Action == protocol.SelfServiceInstall {
			app = it.App
		}
	}
	a := New((&canal{loja: loja}).call)
	a.Addr = "127.0.0.1:5555"
	ver := func(q string) string { return get(a, a.base()+"?aba="+q).Body.String() }
	if strings.Contains(ver("loja"), "computador anterior") {
		t.Error("sem outro computador")
	}
	loja.Catalog.Previous = &protocol.SelfServicePrevious{Computer: "NB-<VELHO>", Last: time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC), Apps: []string{app, "outro-qualquer"}}
	pg := ver("loja")
	if !strings.Contains(pg, "Do seu computador anterior") || !strings.Contains(pg, "NB-&lt;VELHO&gt;, que você usou até 19/12/2026") || strings.Count(pg, "confirmar="+app) != 2 {
		t.Error("a lista na loja")
	}
	if pg := ver("loja&busca=x"); strings.Contains(pg, "Do seu computador anterior") {
		t.Error("com a busca, só o que ela acha")
	}
	if pg := ver("atualizacoes"); !strings.Contains(pg, "Falta um programa do que você usava antes") {
		t.Error("o lembrete")
	}
	loja.Catalog.Previous.Apps = []string{"outro-qualquer"}
	if strings.Contains(ver("loja"), "computador anterior") {
		t.Error("nada a instalar por aqui")
	}
}
