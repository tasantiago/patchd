package protocol

import (
	"slices"
	"testing"
	"unicode/utf8"
)

func TestPerguntasDoAssunto(t *testing.T) {
	for id, qs := range helpAsks {
		if !slices.ContainsFunc(HelpCategories, func(c struct{ ID, Label string }) bool { return c.ID == id }) {
			t.Errorf("assunto que não existe: %q", id)
		}
		if len(qs) == 0 || len(qs) > 3 {
			t.Errorf("%s: %d perguntas", id, len(qs))
		}
		for _, q := range qs {
			if q.Ask == "" || q.Short == "" || utf8.RuneCountInString(q.Short) > 24 {
				t.Errorf("%s: %+v", id, q)
			}
		}
	}
	if HelpAsks("outro") != nil {
		t.Error("outro assunto não tem perguntas")
	}
}

func TestRespostasNoTexto(t *testing.T) {
	for _, c := range []struct {
		assunto   string
		respostas []string
		quer      string
	}{
		{"impressora", []string{"  a do\ncorredor ", "sim"}, "Não sai nada\nImpressora: a do corredor\nOutra pessoa imprime: sim"},
		{"impressora", []string{"", "não"}, "Não sai nada\nOutra pessoa imprime: não"},
		{"impressora", nil, "Não sai nada"},
		{"impressora", []string{"", "", "sobra"}, "Não sai nada"},
		{"outro", []string{"x"}, "Não sai nada"},
		{"nao-existe", []string{"x"}, "Não sai nada"},
	} {
		if g := WithHelpAnswers(c.assunto, "Não sai nada", c.respostas); g != c.quer {
			t.Errorf("%s %q: %q", c.assunto, c.respostas, g)
		}
	}
}
