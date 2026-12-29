package main

import (
	"context"
	"fmt"
	"net/http"
	"sync"
	"time"
)

// O /readyz diz se o servidor consegue trabalhar agora: o processo responde e o banco também. O /healthz continua dizendo só que o processo está de pé, porque é o
// que o contêiner usa para decidir reiniciar, e reiniciar o patchd não conserta o banco.

const (
	readyTimeout = 2 * time.Second
	// A resposta vale por este tempo: a rota é aberta, e uma rajada de pedidos não vira uma rajada de consultas.
	readyCache = 2 * time.Second
)

func readyHandler(ping func(context.Context) error, now func() time.Time) http.HandlerFunc {
	var mu sync.Mutex
	var at time.Time
	var ok bool
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if n := now(); at.IsZero() || n.Sub(at) >= readyCache {
			// Sem o contexto do pedido: quem desiste no meio não pode dizer aos outros que o banco caiu.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), readyTimeout)
			ok = ping(ctx) == nil
			cancel()
			at = now()
		}
		good := ok
		mu.Unlock()
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		if !good { // sem o erro: ele traz o endereço e o usuário do banco
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprintln(w, "o banco de dados não responde")
			return
		}
		fmt.Fprintln(w, "ok")
	}
}
