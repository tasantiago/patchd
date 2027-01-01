package alerts

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

// O computador sem o agente que ligou avisa uma vez, na hora; os que ligam logo depois vão juntos, e não um por mensagem.
func TestLigouSemAgente(t *testing.T) {
	agora := time.Date(2027, 1, 4, 11, 0, 0, 0, time.UTC)
	var lista []Arrival
	var falha error
	src := &ArrivalSource{}
	cx := &caixa{}
	w := &Watcher{Store: store.NewMemory(), Mail: cx, Kinds: []string{KindArrivals}, PublicURL: "https://patchd.exemplo.local:8443", Now: func() time.Time { return agora }, Arrivals: src.List}
	passa := func(quer int) string {
		t.Helper()
		antes := len(cx.msgs)
		if _, err := w.Step(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(cx.msgs)-antes != quer {
			t.Fatalf("mandou %d, queria %d: %q", len(cx.msgs)-antes, quer, cx.msgs[antes:])
		}
		if quer == 0 {
			return ""
		}
		return cx.msgs[len(cx.msgs)-1]
	}
	passa(0) // o servidor ainda não subiu
	src.Set(func(context.Context) ([]Arrival, error) { return lista, falha })
	passa(0)
	lista = []Arrival{{Key: "ligou:a:1", Name: "PC-EXEMPLO40", IP: "192.0.2.40", System: "Windows (TTL 128)", Near: "PC900001 (Anexo)", At: agora, Up: true}}
	m := passa(1)
	for _, quer := range []string{"Sem o agente e ligado agora: PC-EXEMPLO40", "192.0.2.40 · Windows (TTL 128) · ligou em", "perto de PC900001 (Anexo)", "Instale agora", "/painel/descoberta?situacao=ligado"} {
		if !strings.Contains(m, quer) {
			t.Errorf("sem %q em %q", quer, m)
		}
	}
	passa(0) // o mesmo não repete

	// Mais 30 em seguida: esperam o intervalo e saem numa mensagem só.
	for i := range 30 {
		lista = append(lista, Arrival{Key: fmt.Sprintf("ligou:%d:1", i), IP: fmt.Sprintf("192.0.2.%d", 100+i), System: "Linux ou Mac (TTL 64)", At: agora})
	}
	agora = agora.Add(time.Minute)
	passa(0)
	agora = agora.Add(arrivalGap)
	if m = passa(1); !strings.Contains(m, "30 computadores sem o agente estão ligados") || strings.Contains(m, "192.0.2.40 ") || !strings.Contains(m, "Sem nome · 192.0.2.100") || !strings.Contains(m, "respondeu em") || strings.Contains(m, "192.0.2.129 ") {
		t.Errorf("em lote: %q", m)
	}
	passa(0)

	falha = errors.New("banco fora")
	agora = agora.Add(time.Hour)
	if _, err := w.Step(context.Background()); err == nil || !strings.Contains(err.Error(), "banco fora") {
		t.Errorf("a falha sumiu: %v", err)
	}
	w.Kinds = []string{KindRequests}
	if _, err := w.Step(context.Background()); err != nil {
		t.Errorf("desligado, ainda pergunta: %v", err)
	}
}
