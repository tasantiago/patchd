package agent

import (
	"testing"
	"time"
)

func TestSinalDeVida(t *testing.T) {
	agora := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	var disse []time.Time
	a := &Agent{Alive: func(t time.Time) { disse = append(disse, t) }}
	a.now = func() time.Time { return agora }
	a.expect(time.Hour)
	agora = agora.Add(10 * time.Hour) // o computador dormiu: o relógio da parede andou, e o da espera não
	a.stillAlive()
	if len(disse) != 2 || disse[1].Sub(agora) < 59*time.Minute || disse[1].Sub(agora) > time.Hour {
		t.Errorf("%v", disse)
	}
	a.expect(-time.Second)
	n := len(disse)
	a.stillAlive()
	if len(disse) != n {
		t.Error("vencido, e continuou dizendo que está vivo")
	}
	(&Agent{}).expect(time.Hour) // ninguém vigia
}
