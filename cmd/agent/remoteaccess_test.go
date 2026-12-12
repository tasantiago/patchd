package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/tasantiago/patchd/internal/remoteaccess"
)

// O agente chama closeRustDeskLeftover ao subir em todo sistema; fora do Windows, com nil (o
// remoteaccess.New de lá). Tem de voltar na hora, sem pânico.
func TestFecharRestoDoRustDeskSemResto(t *testing.T) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		closeRustDeskLeftover(context.Background(), nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
		closeRustDeskLeftover(context.Background(), &remoteaccess.Leftover{Dir: t.TempDir()}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("não voltou")
	}
}
