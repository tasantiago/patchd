package canal

import (
	"context"
	"runtime"
	"testing"
	"time"
)

// Entre uma espera e a seguinte a máquina continua ligada, desde o primeiro instante: sair da lista e anotar a hora são uma
// coisa só.
func TestLigadaAoSairDaEspera(t *testing.T) {
	h := New()
	for i := range 3000 {
		ctx, cancel := context.WithCancel(t.Context())
		fim := make(chan struct{})
		h.mu.Lock()
		delete(h.seen, "m1") // a última espera foi há muito tempo
		h.mu.Unlock()
		go func() { h.Wait(ctx, "m1", time.Hour); close(fim) }()
		for !h.IsConnected("m1") {
			runtime.Gosched()
		}
		if i%2 == 0 {
			go cancel()
		} else {
			go h.Notify("m1", "job")
		}
		for h.IsConnected("m1") {
			runtime.Gosched()
		}
		if !h.Present("m1") {
			t.Fatalf("volta %d: ligada, e pareceu desligada", i)
		}
		<-fim
		cancel()
	}
}
