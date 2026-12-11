package logging

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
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
