package jobs

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestParametrosDaMensagem(t *testing.T) {
	if p, err := ParseMessageParams(json.RawMessage(`{"text":"Reinicie, por favor.\nObrigado","by":"ana"}`)); err != nil || p.By != "ana" {
		t.Errorf("%+v %v", p, err)
	}
	for _, ruim := range []MessageParams{{}, {Text: "oi", By: "ana"}, {Text: "bom dia"}, {Text: " bom dia", By: "ana"}, {Text: strings.Repeat("a", MaxMessage+1), By: "ana"},
		{Text: "bom\x1bdia", By: "ana"}, {Text: "bom\u202edia", By: "ana"}, {Text: "bom dia", By: "ana\nTI"}, {Text: "bom \xff dia", By: "ana"}} {
		if err := ruim.Validate(); err == nil {
			t.Errorf("aceitou %+v", ruim)
		}
	}
	if _, err := ParseMessageParams(json.RawMessage(`{"text":"bom dia","by":"ana","url":"x"}`)); err == nil {
		t.Error("campo a mais")
	}
	if !KnownType(TypeMessage) {
		t.Error("tipo")
	}
}
