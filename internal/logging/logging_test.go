package logging

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNovoLogger(t *testing.T) {
	var b bytes.Buffer
	l, err := New(&b, "WARN", " JSON ")
	if err != nil {
		t.Fatal(err)
	}
	l.Info("não sai")
	l.Warn("sai", "maquina", "m1")
	var linha map[string]any
	if err := json.Unmarshal(b.Bytes(), &linha); err != nil || linha["msg"] != "sai" || linha["maquina"] != "m1" || strings.Contains(b.String(), "não sai") {
		t.Fatalf("json no nível warn: %q %v", b.String(), err)
	}
	b.Reset()
	l, _ = New(&b, "debug", "text")
	l.Debug("detalhe")
	if !strings.Contains(b.String(), "level=DEBUG msg=detalhe") {
		t.Fatalf("text no nível debug: %q", b.String())
	}
	for _, c := range [][2]string{{"verboso", "text"}, {"info", "xml"}, {"", "json"}} {
		if Check(c[0], c[1]) == nil {
			t.Errorf("%q/%q aceito", c[0], c[1])
		}
		if l, err := New(&b, c[0], c[1]); err == nil || l != nil {
			t.Errorf("New %q/%q: %v", c[0], c[1], err)
		}
	}
	if Check("error", "json") != nil {
		t.Error("error/json recusado")
	}
}

// O log guarda o que vem de fora. Um valor gigante não pode virar uma linha gigante, em nenhum dos formatos nem dos tipos que o código usa.
func TestValorGiganteNoLog(t *testing.T) {
	grande := strings.Repeat("é", 1<<20)
	for _, f := range []string{"json", "text"} {
		for nome, v := range map[string]any{"texto": grande, "erro": errors.New(grande), "lista": []string{"a", grande}, "bytes": []byte(grande)} {
			var b bytes.Buffer
			l, _ := New(&b, "info", f)
			l.Info("m", "de fora", v)
			if b.Len() > 4*maxValue || !strings.Contains(b.String(), "bytes)") || !utf8.Valid(b.Bytes()) {
				t.Errorf("%s/%s: %d bytes", f, nome, b.Len())
			}
		}
	}
	// O que cabe sai como sempre.
	var b bytes.Buffer
	l, _ := New(&b, "info", "json")
	l.Info("m", "n", 3, "lista", []string{"a", "b"}, "erro", errors.New("não deu"), "nulo", nil)
	if s := b.String(); !strings.Contains(s, `"n":3,"lista":["a","b"],"erro":"não deu","nulo":null`) {
		t.Error(s)
	}
}
