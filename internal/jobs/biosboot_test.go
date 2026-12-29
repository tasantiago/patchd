package jobs

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParametrosDaOrdemDeInicializacao(t *testing.T) {
	for s, ok := range map[string]bool{
		`{"first":"disco"}`:                      true,
		`{"order":["0003:usb","0000:disco"]}`:    true,
		`{"first":"placa"}`:                      false,
		`{"first":"disco","order":["0003:usb"]}`: false,
		`{}`:                                     false,
		`{"order":["0003:usb","0003:usb"]}`:      false,
		`{"order":["3"]}`:                        false,
		`{"first":"disco","x":1}`:                false,
	} {
		if _, err := ParseBIOSBootParams(json.RawMessage(s)); (err == nil) != ok {
			t.Errorf("%s: %v", s, err)
		}
	}
}

func TestReinicioPorOutraEntrada(t *testing.T) {
	for alvo, ok := range map[string]bool{"usb": true, "rede": true, "0003:usb": true, "dvd": false, "": false, "0003": false} {
		if _, err := RebootIntoParamsJSON(5*time.Minute, RebootNext(alvo)); (err == nil) != ok {
			t.Errorf("%q: %v", alvo, err)
		}
	}
	if _, err := ParseRebootParams(json.RawMessage(`{"delay_minutes":5,"tela":"partida:usb"}`)); err == nil {
		t.Error("sem ter sido pedido pela TI")
	}
	if _, ok := BootTarget(RebootIntoBIOS); ok {
		t.Error("a tela da BIOS não é uma entrada")
	}
}
