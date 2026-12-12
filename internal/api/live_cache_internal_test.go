package api

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/store"
)

type contaLeituras struct {
	*store.Memory
	n atomic.Int32
}

func (c *contaLeituras) LiveFleet(ctx context.Context, now time.Time, window time.Duration) (store.LiveFleet, error) {
	c.n.Add(1)
	return c.Memory.LiveFleet(ctx, now, window)
}

// Com a cópia ligada, várias telas recarregando dentro de 10 s fazem uma leitura só (inclusive
// juntas, ao mesmo tempo); passado o prazo, lê de novo. Desligada (testes, memória), lê sempre.
func TestAoVivoCopiaCompartilhada(t *testing.T) {
	st := &contaLeituras{Memory: store.NewMemory()}
	agora := time.Date(2026, 12, 12, 15, 0, 0, 0, time.UTC)
	a := &api{store: st, logger: slog.New(slog.DiscardHandler), now: func() time.Time { return agora }}
	a.live.ttl = DefaultLiveCacheTTL
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); a.liveRead(context.Background(), agora) }()
	}
	wg.Wait()
	a.liveRead(context.Background(), agora.Add(9*time.Second))
	if n := st.n.Load(); n != 1 {
		t.Fatalf("dentro do prazo: %d leituras, queria 1", n)
	}
	a.liveRead(context.Background(), agora.Add(10*time.Second))
	if n := st.n.Load(); n != 2 {
		t.Fatalf("depois do prazo: %d leituras, queria 2", n)
	}
	a.live.ttl = 0
	a.liveRead(context.Background(), agora)
	a.liveRead(context.Background(), agora)
	if n := st.n.Load(); n != 4 {
		t.Fatalf("desligada: %d leituras, queria 4", n)
	}
}
