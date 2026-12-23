package safego

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func TestLoopRecomeca(t *testing.T) {
	var log bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	voltas := 0
	fim := make(chan struct{})
	go func() {
		defer close(fim)
		loop(ctx, slog.New(slog.NewTextHandler(&log, nil)), "alertas", time.Millisecond, func(context.Context) {
			if voltas++; voltas < 3 {
				panic("dado ruim")
			}
		})
	}()
	select {
	case <-fim:
	case <-time.After(5 * time.Second):
		t.Fatal("não terminou")
	}
	if voltas != 3 || strings.Count(log.String(), "tarefa=alertas") != 2 || !strings.Contains(log.String(), "safego_test.go") {
		t.Errorf("%d voltas\n%s", voltas, log.String())
	}
}

func TestLoopParaComOContexto(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	fim := make(chan struct{})
	go func() {
		defer close(fim)
		loop(ctx, slog.New(slog.DiscardHandler), "x", time.Hour, func(context.Context) { cancel(); panic("x") })
	}()
	select {
	case <-fim:
	case <-time.After(5 * time.Second):
		t.Fatal("ficou esperando depois do fim")
	}
}

func TestTry(t *testing.T) {
	quer := errors.New("comum")
	if err := Try(func() error { return quer }); err != quer {
		t.Error(err)
	}
	var pe *PanicError
	if err := Try(func() error { panic("dado ruim") }); !errors.As(err, &pe) || err.Error() != "pânico: dado ruim" || !strings.Contains(pe.Stack, "TestTry") {
		t.Error(err)
	}
	if Do(nil, "x", func() {}) || !Do(slog.New(slog.DiscardHandler), "x", func() { panic(1) }) {
		t.Error("Do")
	}
}
