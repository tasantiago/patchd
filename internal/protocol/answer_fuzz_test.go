package protocol

import (
	"testing"
	"unicode"
	"unicode/utf8"
)

// O corte da resposta de uma pergunta (o que o agente manda vira tabela no painel e CSV): o
// resultado é UTF-8 válido, sem controle, nos limites, e cortar de novo não muda nada.
func FuzzCorteDaResposta(f *testing.F) {
	f.Add("chave", "Nome do programa", "1.0", "EXEMPLO\\ana", " C:\\Arquivos de Programas\\x ", "nota\x00com\nquebra")
	f.Add("", "", "", "", "", "")
	f.Add("\xff\xfe", "é\u0301", "  ", "\t", "…", "\u202e")
	f.Fuzz(func(t *testing.T, key, name, ver, user, where, note string) {
		in := []AnswerItem{{Key: key, Name: name, Version: ver, User: user, Source: "registro", Where: where, Note: note}}
		out, _ := ClipAnswerItems(in)
		again, _ := ClipAnswerItems(out)
		if len(out) != len(again) || (len(out) == 1 && out[0] != again[0]) {
			t.Fatalf("cortar de novo mudou: %+v → %+v", out, again)
		}
		for _, it := range out {
			for i, f := range []struct {
				v string
				n int
			}{{it.Key, maxAnswerKey}, {it.Name, maxAnswerName}, {it.Version, maxAnswerVersion}, {it.User, maxAnswerUser},
				{it.Where, maxAnswerWhere}, {it.Note, maxAnswerNote}} {
				if !utf8.ValidString(f.v) || utf8.RuneCountInString(f.v) > f.n {
					t.Fatalf("campo %d: %q", i, f.v)
				}
				for _, r := range f.v {
					if unicode.IsControl(r) {
						t.Fatalf("campo %d com controle: %q", i, f.v)
					}
				}
			}
			if it.Key == "" {
				t.Fatalf("item sem chave: %+v", it)
			}
		}
	})
}
