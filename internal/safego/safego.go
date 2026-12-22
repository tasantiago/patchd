// Package safego roda as tarefas de fundo sem que um defeito numa delas derrube o processo.
//
// Em Go, um pânico numa goroutine encerra o programa inteiro. Nas requisições, o servidor já o
// transforma num erro 500 (internal/api/middleware.go); nas tarefas de fundo, um dado inesperado (o
// inventário de uma máquina, a resposta de um catálogo) derrubaria o painel e os check-ins de todo o
// parque, de novo a cada partida. Aqui o pânico vira uma linha de erro no log, com a pilha, e a tarefa
// volta depois de uma espera.
package safego

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"
)

// retryAfter: a espera antes de recomeçar uma tarefa que caiu.
const retryAfter = time.Minute

// Loop roda, em outra goroutine, uma tarefa que só termina com o ctx. Se ela cair, recomeça.
func Loop(ctx context.Context, logger *slog.Logger, name string, run func(context.Context)) {
	go loop(ctx, logger, name, retryAfter, run)
}

func loop(ctx context.Context, logger *slog.Logger, name string, wait time.Duration, run func(context.Context)) {
	for Do(logger, name, func() { run(ctx) }) {
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}

// Go roda, em outra goroutine, uma tarefa que termina sozinha.
func Go(logger *slog.Logger, name string, run func()) {
	go Do(logger, name, run)
}

// Do roda aqui mesmo e diz se caiu. Serve para um item de uma lista: o que cai não leva os outros.
func Do(logger *slog.Logger, name string, run func()) (fell bool) {
	defer func() {
		if v := recover(); v != nil {
			fell = true
			if logger == nil {
				logger = slog.Default()
			}
			logger.Error("pânico numa tarefa de fundo: o servidor segue", "tarefa", name, "panic", fmt.Sprint(v), "stack", string(debug.Stack()))
		}
	}()
	run()
	return false
}

// PanicError é um pânico devolvido como erro (Try).
type PanicError struct {
	Value any
	Stack string
}

func (e *PanicError) Error() string { return fmt.Sprintf("pânico: %v", e.Value) }

// Try roda e devolve o pânico como erro, para quem já trata o erro de cada item.
func Try(run func() error) (err error) {
	defer func() {
		if v := recover(); v != nil {
			err = &PanicError{Value: v, Stack: string(debug.Stack())}
		}
	}()
	return run()
}
