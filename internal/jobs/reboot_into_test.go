package jobs

import (
	"encoding/json"
	"testing"
	"time"
)

func TestReinicioQueParaNumaTela(t *testing.T) {
	for _, tela := range []string{RebootIntoBIOS, RebootIntoOptions} {
		raw, err := RebootIntoParamsJSON(5*time.Minute, tela)
		if err != nil {
			t.Fatal(err)
		}
		if p, err := ParseRebootParams(raw); err != nil || p.Into != tela || !p.Asked {
			t.Errorf("%s: %+v %v", tela, p, err)
		}
	}
	// Sem a tela, o job de sempre não muda de forma: os agentes anteriores recusam campo que não conhecem.
	if raw, _ := RebootParamsJSON(5 * time.Minute); string(raw) != `{"delay_minutes":5}` {
		t.Errorf("%s", raw)
	}
	for _, ruim := range []string{
		`{"delay_minutes":5,"tela":"bios"}`, `{"delay_minutes":5,"asked":true,"tela":"disco"}`, `{"delay_minutes":5,"asked":true,"force":true,"tela":"bios"}`,
		`{"delay_minutes":5,"asked":true,"quiet":true,"tela":"bios"}`, `{"delay_minutes":5,"asked":true,"at":"2026-12-29T02:00:00Z","tela":"bios"}`,
	} {
		if _, err := ParseRebootParams(json.RawMessage(ruim)); err == nil {
			t.Errorf("aceitou %s", ruim)
		}
	}
	if _, err := RebootIntoParamsJSON(5*time.Minute, ""); err != nil {
		t.Error(err) // vira o reinício pedido de sempre
	}
}
