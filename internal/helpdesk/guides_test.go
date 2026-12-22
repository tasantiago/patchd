package helpdesk

import "testing"

var guias = []Guide{
	{ID: 1, Title: "Instalar a impressora do corredor", Text: "1. Abra Impressoras.\n2. Escolha a do andar.", Category: "impressora"},
	{ID: 2, Title: "Trocar a senha vencida", Text: "Entre em https://senha.exemplo.local com a senha antiga.", Category: "acesso"},
	{ID: 3, Title: "Papel preso", Text: "Desligue a impressora, abra a tampa e puxe o papel devagar.", Category: "impressora"},
	{ID: 4, Title: "Wi-Fi do visitante", Text: "Peça o código na portaria.", Category: "internet", Failed: 5, Helped: 1},
}

func ids(l []Guide) (out []int64) {
	for _, g := range l {
		out = append(out, g.ID)
	}
	return out
}

func igual(a []int64, b ...int64) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestBuscaDeGuias(t *testing.T) {
	for q, quer := range map[string][]int64{"": {1, 2, 3, 4}, "IMPRESSORA": {1, 3}, "impressora papel": {3}, "código": {4}, "codigo": {4}, "nada disso": nil} {
		if g := ids(SearchGuides(q, guias)); !igual(g, quer...) {
			t.Errorf("%q: %v, quer %v", q, g, quer)
		}
	}
}

func TestGuiaQueCombina(t *testing.T) {
	for _, c := range []struct {
		assunto, texto string
		quer           []int64
	}{
		{"impressora", "A impressora do corredor não imprime", []int64{1}},
		{"impressora", "tem papel preso na impressora", []int64{3, 1}},
		{"acesso", "minha SENHA venceu", []int64{2}},
		{"outro", "preciso de uma cadeira nova", nil},
		{"impressora", "não sai nada", nil},                                   // o assunto sozinho não basta
		{"internet", "wi-fi do visitante não entra, código da portaria", nil}, // quem leu diz que não serve
	} {
		if g := ids(MatchGuides(c.assunto, c.texto, guias, 2)); !igual(g, c.quer...) {
			t.Errorf("%q: %v, quer %v", c.texto, g, c.quer)
		}
	}
	if g := MatchGuides("impressora", "papel preso na impressora do corredor", guias, 1); len(g) != 1 {
		t.Errorf("o limite: %v", ids(g))
	}
}
