package shield

import (
	"strings"
	"testing"
	"time"
)

// O critério da segurança do dispositivo: desligado por padrão; ligado, dá prazo e é da TI
// (não quebra a sequência de ninguém); sem dado, é desconhecido.
func TestCriterioDoDispositivo(t *testing.T) {
	p := Default()
	if p.Criteria[CritDevice].Enabled {
		t.Fatal("nasce desligado")
	}
	if err := p.Validate(); err != nil {
		t.Fatal(err)
	}
	p.Criteria = map[Criterion]CriterionPolicy{CritDevice: {Enabled: true, Weight: 10, Mandatory: true, GraceDays: 15}}
	agora := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	ver := func(e Evidence) (Result, CriterionResult) {
		e.LastSeen = agora
		r := Evaluate(&p, e, agora)
		return r, r.Criteria[0]
	}
	if r, c := ver(Evidence{}); c.Status != Desconhecido || r.Sealed {
		t.Errorf("sem dado: %+v", c)
	}
	if r, c := ver(Evidence{DeviceKnown: true}); c.Status != Conforme || !r.Sealed {
		t.Errorf("em ordem: %+v", c)
	}
	e := Evidence{DeviceKnown: true, DeviceBad: []string{"Firewall"}, DeviceWarn: []string{"Secure Boot"}}
	if _, c := ver(e); c.Status != DentroPrazo || c.Blame != BlameIT || !strings.Contains(c.Detail, "Firewall") || strings.Contains(c.Detail, "Secure Boot") {
		t.Errorf("no prazo: %+v", c)
	}
	e.Since = map[Criterion]time.Time{CritDevice: agora.Add(-20 * 24 * time.Hour)}
	if r, c := ver(e); c.Status != NaoConforme || r.UserFault {
		t.Errorf("vencido: %+v, culpa da pessoa %v", c, r.UserFault)
	}
	e.DeviceBad = nil
	if _, c := ver(e); c.Status != Parcial || !strings.Contains(c.Detail, "Secure Boot") {
		t.Errorf("só atenção: %+v", c)
	}
}
