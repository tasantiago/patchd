package provision

import (
	"testing"
	"time"
)

func TestResultadoDaFicha(t *testing.T) {
	agora := time.Now()
	var soma Tally
	for _, c := range []struct {
		o Order
		a Attempt
		r string
	}{
		{Order{State: Delivered}, Attempt{Began: true, Stops: 2}, OutcomeSuccess}, // refez e deu certo
		{Order{State: Delivered}, Attempt{}, OutcomeSuccess},                      // o pen drive sem rede não conta nada
		{Order{State: Canceled}, Attempt{Began: true, Stops: 1}, OutcomeFailure},
		{Order{State: Canceled}, Attempt{}, OutcomeCanceled},
		{Order{State: Canceled, InstalledAt: &agora}, Attempt{Began: true}, OutcomeCanceled},
		{Order{State: Installed}, Attempt{Began: true}, OutcomePending},
		{Order{State: Prepared}, Attempt{}, OutcomePending},
	} {
		if r := c.o.Outcome(c.a); r != c.r {
			t.Errorf("%s %+v: %s em vez de %s", c.o.State, c.a, r, c.r)
		}
		soma.Add(c.o, c.a)
	}
	if soma != (Tally{Success: 2, Failure: 1, Canceled: 2, Pending: 2, Stops: 3}) {
		t.Errorf("%+v", soma)
	}
	if p, ok := soma.Rate(); !ok || p != 66 { // para baixo: 2 de 3 não são 67
		t.Errorf("%d %v", p, ok)
	}
	if _, ok := (Tally{Canceled: 3, Pending: 1}).Rate(); ok {
		t.Error("sem nenhuma terminada, não há taxa")
	}
}
