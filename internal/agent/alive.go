package agent

import (
	"context"
	"time"
)

// O sinal de vida (docs/recuperacao.md): quem vigia o agente precisa distinguir o que espera a hora do check-in do que travou. O laço diz até quando deve
// passar por aqui de novo, e um lembrete refaz a conta a cada poucos minutos: o computador que dormiu não faz o prazo vencer, porque o relógio da espera
// dormiu junto.

const (
	aliveEvery = 5 * time.Minute
	// aliveSlack: a espera termina, e o laço leva um instante para dizer que passou.
	aliveSlack = 15 * time.Minute
	// longCheckin: um check-in com busca, instalações e scripts leva horas. Mais que isto é um que não volta.
	longCheckin = 12 * time.Hour
)

func (a *Agent) expect(d time.Duration) {
	if a.Alive == nil {
		return
	}
	at := time.Now().Add(d) // com o relógio da espera, e não com o da parede
	a.due.Store(&at)
	a.Alive(a.now().Add(d))
}

func (a *Agent) aliveLoop(ctx context.Context) {
	t := time.NewTicker(aliveEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			a.stillAlive()
		}
	}
}

func (a *Agent) stillAlive() {
	if left := time.Until(*a.due.Load()); left > 0 { // vencido: o último sinal fica como está, e é ele que denuncia
		a.Alive(a.now().Add(left))
	}
}

// SavedRelay é o relé que o servidor mandou no último check-in. Quem vigia o agente fala por ele quando o servidor não responde direto.
func SavedRelay(dir string) string {
	st, err := loadState(dir)
	if err != nil {
		return ""
	}
	return st.Relay
}
