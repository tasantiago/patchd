package sensor

import (
	"strings"
	"testing"
)

// Os números do words.go são os das palavras daqui: nem uma a mais, nem uma a menos.
func TestPalavrasDoVigia(t *testing.T) {
	for _, c := range []struct {
		nome     string
		conjunto wordSet
		palavras string
	}{
		{"interpreters", interpreters, "powershell pwsh cmd wscript cscript mshta rundll32 regsvr32 msiexec bitsadmin certutil curl wget python python3 pythonw perl ruby node sh bash zsh dash osascript env java javaw"},
		{"fetchWords", fetchWords, "downloadstring downloadstringasync downloadfile downloadfileasync downloaddata downloaddataasync invoke-webrequest invoke-restmethod start-bitstransfer iwr irm iex invoke-expression scrobj javascript: vbscript: urlcache /transfer"},
		{"addressWords", addressWords, "mshta /i:"},
		{"unwrapWords", unwrapWords, "frombase64string"},
	} {
		l := strings.Fields(c.palavras)
		for _, w := range l {
			if !c.conjunto.has(w) || !c.conjunto.has(strings.ToUpper(w)) {
				t.Errorf("%s: falta %q (0x%016x)", c.nome, w, wordID(w))
			}
		}
		if len(l) != len(c.conjunto) {
			t.Errorf("%s: %d números para %d palavras", c.nome, len(c.conjunto), len(l))
		}
	}
}
