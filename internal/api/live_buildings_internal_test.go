package api

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// D8: a grade dos prédios mostra no máximo liveBuildingsMax e diz quantos ficaram fora; cada
// mostrador leva o nome do prédio para o leitor de tela; o mostrador "Em dia" fica vazio sem a
// conformidade ou sem máquina avaliada.
func TestGradeDosPredios(t *testing.T) {
	var bs []liveBuilding
	for i := range liveBuildingsMax + 3 {
		bs = append(bs, liveBuilding{ID: int64(i + 1), Name: fmt.Sprintf("PREDIO TESTE %02d", i), Total: 4, Online: 2, CompOK: 1, CompN: 2})
	}
	v, more := liveBuildingViews(bs, true)
	if len(v) != liveBuildingsMax || more != 3 {
		t.Fatalf("grade: %d prédios, %d fora; quer %d e 3", len(v), more, liveBuildingsMax)
	}
	g := v[0]
	if g.Online.Aria != "PREDIO TESTE 00 · Online agora: 50% (2 de 4)" || g.Comp.Aria != "PREDIO TESTE 00 · Em dia: 50% (1 de 2 avaliados)" {
		t.Errorf("aria: %q / %q", g.Online.Aria, g.Comp.Aria)
	}
	if g.Href != "/painel/inventario?predio=PREDIO+TESTE+00" || g.Online.Href != g.Href || g.Comp.Href != g.Href {
		t.Errorf("links: %q %q %q", g.Href, g.Online.Href, g.Comp.Href)
	}
	if v, _ := liveBuildingViews(bs[:1], false); v[0].Comp.Class != "g-vazio" || v[0].Comp.Sub != "não veio nesta leitura" {
		t.Errorf("sem conformidade: %q", v[0].Comp.Class)
	}
	if v, more := liveBuildingViews(nil, true); v != nil || more != 0 {
		t.Errorf("sem prédios: %v %d", v, more)
	}
}

// A ordem da grade: menos online primeiro, depois menos em dia (sem avaliação antes de qualquer
// avaliação), depois o nome e o ID. É uma ordem de verdade: embaralhar a entrada não muda a saída.
func TestOrdemDosPredios(t *testing.T) {
	quer := []liveBuilding{
		{ID: 5, Name: "C", Total: 10, Online: 1},
		{ID: 4, Name: "B", Total: 2, Online: 1, CompN: 0},
		{ID: 3, Name: "A", Total: 2, Online: 1, CompOK: 0, CompN: 1},
		{ID: 2, Name: "A", Total: 2, Online: 1, CompOK: 1, CompN: 1},
		{ID: 6, Name: "A", Total: 2, Online: 1, CompOK: 1, CompN: 1},
		{ID: 1, Name: "Z", Total: 3, Online: 3},
	}
	nomes := func(l []liveBuilding) string {
		var s []string
		for _, b := range l {
			s = append(s, fmt.Sprintf("%s#%d", b.Name, b.ID))
		}
		return strings.Join(s, " ")
	}
	for i := range 20 {
		got := slices.Clone(quer)
		// Uma permutação determinística por volta.
		for j := range got {
			k := (j*7 + i*3) % len(got)
			got[j], got[k] = got[k], got[j]
		}
		sortLiveBuildings(got)
		if nomes(got) != nomes(quer) {
			t.Fatalf("volta %d: %s; quer %s", i, nomes(got), nomes(quer))
		}
	}
}
