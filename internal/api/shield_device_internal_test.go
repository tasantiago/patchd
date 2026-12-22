package api

import (
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/posture"
	"github.com/tasantiago/patchd/internal/shield"
)

// A evidência do dispositivo para o Shield: os graves e os de atenção pelo nome; o antivírus que
// o sistema informa só entra quando a lista de serviços não respondeu; dado velho não vale.
func TestEvidenciaDoDispositivo(t *testing.T) {
	agora := time.Now()
	res := func(id string, l posture.Level) posture.Result {
		c, _ := posture.ByID(id)
		return posture.Result{Check: c, Level: l, Detail: "Antivírus Exemplo"}
	}
	in := &shieldInputs{device: map[string]postureRow{
		"a": {Has: true, SeenAt: agora, Results: []posture.Result{res(posture.Firewall, posture.Bad), res(posture.Boot, posture.Warn), res(posture.Antivirus, posture.OK), res(posture.UAC, posture.Unknown)}},
		"b": {Has: true, SeenAt: agora.Add(-8 * 24 * time.Hour), Results: []posture.Result{res(posture.Firewall, posture.OK)}},
	}}
	var e shield.Evidence
	in.deviceEvidence(&e, "a", agora)
	if !e.DeviceKnown || len(e.DeviceBad) != 1 || len(e.DeviceWarn) != 1 || e.Antivirus == nil || !*e.Antivirus || e.AntivirusDetail != "pelo sistema: Antivírus Exemplo" {
		t.Errorf("%+v", e)
	}
	parado := false
	e = shield.Evidence{Antivirus: &parado, AntivirusDetail: "serviço parado"}
	in.deviceEvidence(&e, "a", agora)
	if *e.Antivirus || e.AntivirusDetail != "serviço parado" {
		t.Errorf("a lista de serviços vence: %+v", e)
	}
	for _, id := range []string{"b", "nenhuma"} {
		e = shield.Evidence{}
		in.deviceEvidence(&e, id, agora)
		if e.DeviceKnown {
			t.Errorf("%s: %+v", id, e)
		}
	}
}

// Quem é atacado não perde ponto: as tentativas de senha não entram na evidência do dispositivo.
func TestTentativasForaDoShield(t *testing.T) {
	agora := time.Now()
	c, _ := posture.ByID(posture.Guesses)
	in := &shieldInputs{device: map[string]postureRow{"m": {Has: true, SeenAt: agora, Results: []posture.Result{{Check: c, Level: posture.Bad}}}}}
	var e shield.Evidence
	in.deviceEvidence(&e, "m", agora)
	if !e.DeviceKnown || len(e.DeviceBad)+len(e.DeviceWarn) != 0 {
		t.Errorf("%+v", e)
	}
}
