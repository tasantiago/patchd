package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestReadyz(t *testing.T) {
	agora := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	var erro error
	vezes := 0
	h := newHandler(http.NotFoundHandler(), nil, readyHandler(func(ctx context.Context) error {
		vezes++
		if _, ok := ctx.Deadline(); !ok {
			t.Error("sem prazo: um banco travado prenderia todos os pedidos")
		}
		return cmpErr(ctx.Err(), erro)
	}, func() time.Time { return agora }))
	pede := func(ctx context.Context, p string) (int, string) {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", p, nil))
		return w.Code, w.Body.String()
	}
	// Quem desiste do pedido não faz o servidor dizer que o banco caiu.
	desistiu, cancela := context.WithCancel(t.Context())
	cancela()
	if c, b := pede(desistiu, "/readyz"); c != 200 || b != "ok\n" {
		t.Errorf("de pé: %d %q", c, b)
	}
	erro = errors.New("failed to connect to `user=patchd database=patchd`: 192.0.2.9:5432")
	for range 50 {
		pede(t.Context(), "/readyz")
	}
	if vezes != 1 {
		t.Errorf("%d consultas ao banco numa rajada", vezes)
	}
	agora = agora.Add(readyCache)
	if c, b := pede(t.Context(), "/readyz"); c != 503 || !strings.Contains(b, "banco") || strings.Contains(b, "192.0.2.9") || strings.Contains(b, "user=") {
		t.Errorf("sem o banco: %d %q", c, b)
	}
	if c, _ := pede(t.Context(), "/healthz"); c != 200 {
		t.Errorf("o /healthz, sem o banco: %d; reiniciar o patchd não conserta o banco", c)
	}
	erro, agora = nil, agora.Add(readyCache)
	if c, _ := pede(t.Context(), "/readyz"); c != 200 {
		t.Errorf("o banco voltou, e não disse: %d", c)
	}
}

func cmpErr(a, b error) error {
	if a != nil {
		return a
	}
	return b
}
