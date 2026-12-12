package patrimonio

import (
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// O arquivo vem de fora (o sistema de patrimônio, às vezes passado pelo Excel). Para qualquer
// entrada: nada de pânico; cada tombo aparece uma vez, só com dígitos e sem zero à esquerda;
// os campos cabem no limite, em UTF-8 válido e sem controle; e a conta fecha (bens +
// repetidos + pulados não passa das linhas lidas).
func FuzzParse(f *testing.F) {
	for _, s := range []string{
		"TOMBO;DEPREDIO;DESALA\n077001;PREDIO TESTE;Sala 1\n77001;PREDIO TESTE;Sala 2\n;x;y\n",
		"\xef\xbb\xbfUO,TOMBO,DEBEM\nA,0001,\"Micro, com vírgula\"\n",
		"tombo\n\"12\"\"3\"\n\xe9\xe7\n000\n",
		"TOMBO\n",
		"",
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		res, err := Parse(strings.NewReader(string(data)))
		if err != nil {
			return
		}
		seen := map[string]bool{}
		for _, it := range res.Items {
			if it.Tombo == "" || it.Tombo[0] == '0' || seen[it.Tombo] {
				t.Fatalf("tombo inválido ou repetido: %q", it.Tombo)
			}
			for _, c := range it.Tombo {
				if c < '0' || c > '9' {
					t.Fatalf("tombo com não dígito: %q", it.Tombo)
				}
			}
			seen[it.Tombo] = true
			for _, v := range []string{it.Building, it.Room, it.Unit, it.Description, it.Subgroup} {
				if len(v) > maxField || !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) || strings.TrimSpace(v) != v {
					t.Fatalf("campo fora do formato: %q", v)
				}
			}
		}
		lines := strings.Count(string(data), "\n") + 1
		if len(res.Items)+res.Duplicates+res.Skipped > lines || len(res.SkippedAt) > maxSkipped {
			t.Fatalf("conta: %d bens, %d repetidos, %d pulados em %d linhas", len(res.Items), res.Duplicates, res.Skipped, lines)
		}
		if res.Separator != ',' && res.Separator != ';' {
			t.Fatalf("separador %q", res.Separator)
		}
	})
}
