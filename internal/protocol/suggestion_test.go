package protocol

import (
	"strings"
	"testing"
)

func TestTextoDaSugestao(t *testing.T) {
	n, d := CleanSuggestion("  Leitor\tde   PDF \n", "\r\n Linha 1\r\nLinha 2 \r\n")
	if n != "Leitor de PDF" || d != "Linha 1\nLinha 2" {
		t.Fatalf("limpeza: %q %q", n, d)
	}
	if d := CleanText("a\rb\r\r\nc\n"); d != "a\nb\n\nc" {
		t.Errorf("CR solto: %q", d)
	}
	u := SelfServiceUser{Account: `EXEMPLO\ana`, Groups: []string{}}
	if err := (SelfServiceSuggestion{SelfServiceUser: u, Name: n, Detail: d}).Check(); err != nil {
		t.Fatal(err)
	}
	for nome, s := range map[string]SelfServiceSuggestion{
		"conta":          {SelfServiceUser: SelfServiceUser{Account: `a\b\c`}, Name: "Leitor"},
		"nome curto":     {SelfServiceUser: u, Name: "L"},
		"nome longo":     {SelfServiceUser: u, Name: strings.Repeat("é", MaxSuggestionName+1)},
		"nome com linha": {SelfServiceUser: u, Name: "Leitor\nde PDF"},
		"utf8 inválido":  {SelfServiceUser: u, Name: "Leitor \xff"},
		"detalhe longo":  {SelfServiceUser: u, Name: "Leitor", Detail: strings.Repeat("é", MaxSuggestionDetail+1)},
		"direção":        {SelfServiceUser: u, Name: "Leitor \u202e FDP"},
	} {
		if err := s.Check(); err == nil {
			t.Errorf("%s: passou", nome)
		}
	}
	if err := (SelfServiceSuggestion{SelfServiceUser: u, Name: strings.Repeat("é", MaxSuggestionName),
		Detail: strings.Repeat("é", MaxSuggestionDetail)}).Check(); err != nil {
		t.Errorf("no limite, em caracteres: %v", err)
	}
	if !SuggestionOpen(SuggestionNew) || !SuggestionOpen(SuggestionReviewing) || SuggestionOpen(SuggestionAdded) || SuggestionOpen(SuggestionRefused) {
		t.Error("abertas")
	}
}
