package userapp

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/localapi"
)

// Só o "sim" vai ao agente.
func TestAvisaApresentacao(t *testing.T) {
	var avisos atomic.Int64
	a := New(func(_ context.Context, r localapi.Request) (localapi.Response, error) {
		if r.Op == localapi.OpPresenting {
			avisos.Add(1)
		}
		return localapi.Response{}, nil
	})
	roda := func(sim bool) int64 {
		avisos.Store(0)
		ctx, cancela := context.WithTimeout(context.Background(), 60*time.Millisecond)
		defer cancela()
		a.WatchPresenting(ctx, 5*time.Millisecond, func() bool { return sim })
		return avisos.Load()
	}
	if n := roda(false); n != 0 {
		t.Errorf("sem apresentação: %d avisos", n)
	}
	if n := roda(true); n == 0 {
		t.Error("com apresentação, avisa")
	}
}
