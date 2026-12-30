package api

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/tasantiago/patchd/internal/safego"
)

// keptOldest: até que idade a cópia ainda é mostrada enquanto a nova é feita. Mais velha que isso, a página espera.
const keptOldest = 12 * time.Hour

// keptRead guarda o resultado de uma leitura pesada (abrir o inventário do parque inteiro leva segundos). Dentro do prazo, a cópia responde. Passado o prazo, ela
// ainda responde na hora, e uma leitura nova é feita atrás, para a próxima visita: a página diz de quando é o que mostra. Só espera quem chega sem cópia nenhuma,
// ou com uma de mais de keptOldest. Uma leitura por vez: dez telas pedindo juntas não fazem dez.
type keptRead[T any] struct {
	mu    sync.Mutex
	turn  chan struct{} // a vez de ler: cabe um
	at    time.Time     // zero: não há cópia
	value T
}

func (k *keptRead[T]) load(now time.Time) (v T, at time.Time, age time.Duration, ok bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.at.IsZero() || now.Before(k.at) {
		return v, time.Time{}, 0, false
	}
	return k.value, k.at, now.Sub(k.at), true
}

func (k *keptRead[T]) reading() chan struct{} {
	k.mu.Lock()
	defer k.mu.Unlock()
	if k.turn == nil {
		k.turn = make(chan struct{}, 1)
	}
	return k.turn
}

// get devolve o resultado, a hora dele, e se há um mais novo sendo feito.
func (k *keptRead[T]) get(ctx context.Context, logger *slog.Logger, name string, now func() time.Time, ttl time.Duration, read func(context.Context) (T, error)) (T, time.Time, bool, error) {
	v, at, age, ok := k.load(now())
	if ok && age < ttl {
		return v, at, false, nil
	}
	turn := k.reading()
	if ok && age < keptOldest {
		select {
		case turn <- struct{}{}:
			safego.Go(logger, name, func() {
				defer func() { <-turn }()
				if _, _, err := k.read(ctx, now, read); err != nil {
					logger.Error("refazer a lista guardada: fica a anterior", "lista", name, "error", err)
				}
			})
		default: // já há uma sendo feita
		}
		return v, at, true, nil
	}
	select {
	case turn <- struct{}{}:
		defer func() { <-turn }()
	case <-ctx.Done(): // quem pediu desistiu na fila
		return v, time.Time{}, false, ctx.Err()
	}
	if v, at, age, ok := k.load(now()); ok && age < ttl { // alguém a fez enquanto se esperava
		return v, at, false, nil
	}
	v, at, err := k.read(ctx, now, read)
	return v, at, false, err
}

// stampKept: a hora da lista, e o aviso de que há uma mais nova a caminho.
func (a *api) stampKept(at time.Time, renewing bool) string {
	if renewing {
		return a.stamp(at) + "; uma mais nova está sendo feita: recarregue a página em alguns segundos"
	}
	return a.stamp(at)
}

// read lê e guarda. Sem o cancelamento de quem pediu: a leitura serve a todos.
func (k *keptRead[T]) read(ctx context.Context, now func() time.Time, read func(context.Context) (T, error)) (T, time.Time, error) {
	work, cancel := context.WithTimeout(context.WithoutCancel(ctx), complianceTimeout)
	defer cancel()
	v, err := read(work)
	if err != nil {
		return v, time.Time{}, err
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	k.value, k.at = v, now()
	return v, k.at, nil
}
