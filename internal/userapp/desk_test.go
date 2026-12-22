package userapp

import (
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

func TestAbrirChamadoNaCentral(t *testing.T) {
	loja := lojaDeTeste(0)
	c := &canal{loja: loja}
	a := appDeTeste(c)
	ver := func() string { return get(a, a.base()+"?aba=ajuda").Body.String() }
	if b := ver(); strings.Contains(b, "Abrir chamado") || strings.Contains(b, "Pedir ajuda") {
		t.Error("sem nada configurado, sem a aba")
	}
	loja.Catalog.Desk = &protocol.ServiceDesk{Name: "Portal <TI>", URL: "https://chamados.exemplo.local/novo?eq=SALA-1&u=ana", Facts: []protocol.DeskFact{{Label: "Computador", Value: "SALA-1"}, {Label: "Patrimônio", Value: "900001"}}}
	b := ver()
	if !strings.Contains(b, `<a class="btn" href="https://chamados.exemplo.local/novo?eq=SALA-1&amp;u=ana" target="_blank" rel="noopener noreferrer">Abrir o Portal &lt;TI&gt;</a>`) ||
		!strings.Contains(b, "Computador: SALA-1\nPatrimônio: 900001\n</pre>") || !strings.Contains(b, "Abrir chamado") || strings.Contains(b, "<textarea") {
		t.Errorf("a aba:\n%s", b)
	}
	loja.Catalog.Desk.URL = "javascript:alert(1)"
	if b := ver(); strings.Contains(b, "Abrir chamado") || strings.Contains(b, "javascript:") {
		t.Error("endereço que não é da web")
	}
}
