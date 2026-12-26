package texto

import (
	"testing"
	"unicode/utf8"
)

func TestDecode(t *testing.T) {
	for nome, c := range map[string]struct {
		bytes string
		quer  string
		conv  bool
	}{
		"UTF-8":                    {"São João", "São João", false},
		"UTF-8 com a marca":        {"\xef\xbb\xbfSão", "São", false},
		"Windows-1252":             {"S\xe3o \x80 \x93x\x94", "São € “x”", true},
		"UTF-16 do PowerShell":     {"\xff\xfeS\x00\xe3\x00o\x00", "São", true},
		"UTF-16 na outra ordem":    {"\xfe\xff\x00S\x00\xe3\x00o", "São", true},
		"UTF-16 cortado no meio":   {"\xff\xfeS\x00\xe3", "S", true},
		"UTF-16 com par quebrado":  {"\xff\xfe\x00\xd8S\x00", "�S", true},
		"vazio":                    {"", "", false},
		"Windows-1252 sem sentido": {"\x81", "�", true},
	} {
		got, conv := Decode([]byte(c.bytes))
		if string(got) != c.quer || conv != c.conv || !utf8.Valid(got) {
			t.Errorf("%s: %q %t", nome, got, conv)
		}
	}
}
