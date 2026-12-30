package api

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// Passado o prazo, quem abre a página recebe na hora o que há, e a lista nova fica para a visita seguinte. Só a primeira, ou uma cópia velha demais, faz esperar.
func TestListaGuardadaNaoFazEsperar(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var k keptRead[int]
		var reads atomic.Int64
		fails := false
		get := func() (int, time.Duration, bool, time.Duration, error) {
			t0 := time.Now()
			v, at, renewing, err := k.get(t.Context(), slog.New(slog.DiscardHandler), "teste", time.Now, 10*time.Minute, func(context.Context) (int, error) {
				time.Sleep(5 * time.Second) // o banco abrindo o parque
				if fails {
					return 0, errors.New("banco fora")
				}
				return int(reads.Add(1)), nil
			})
			return v, time.Since(at), renewing, time.Since(t0), err
		}
		want := func(what string, v int, renewing bool, waited time.Duration) {
			t.Helper()
			gv, _, gr, gw, err := get()
			if err != nil || gv != v || gr != renewing || gw != waited {
				t.Errorf("%s: %d renovando=%v esperou %v (%v); esperado %d %v %v", what, gv, gr, gw, err, v, renewing, waited)
			}
		}
		var wg sync.WaitGroup
		for range 10 { // dez telas juntas, sem cópia: uma leitura
			wg.Go(func() { want("a primeira", 1, false, 5*time.Second) })
		}
		wg.Wait()
		time.Sleep(9 * time.Minute)
		want("dentro do prazo", 1, false, 0)
		time.Sleep(2 * time.Minute)
		want("passado o prazo", 1, true, 0)
		want("e a seguinte, com a nova a caminho", 1, true, 0)
		time.Sleep(6 * time.Second)
		want("a nova chegou", 2, false, 0)
		fails = true
		time.Sleep(11 * time.Minute)
		want("a renovação que falha deixa a anterior", 2, true, 0)
		time.Sleep(6 * time.Second)
		want("e tenta de novo na próxima visita", 2, true, 0)
		time.Sleep(13 * time.Hour)
		if _, _, _, _, err := get(); err == nil {
			t.Error("uma cópia de ontem, sem banco, foi mostrada como se valesse")
		}
		fails = false
		want("velha demais: espera a nova", 3, false, 5*time.Second)
	})
}
