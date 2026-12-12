package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/jobs"
	"github.com/tasantiago/patchd/internal/protocol"
	"github.com/tasantiago/patchd/internal/telaremota"
)

func TestRunScreens(t *testing.T) {
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	a.ScreenJob = func(_ context.Context, p jobs.ScreenParams) (string, error) {
		switch p.Reason {
		case "vencida":
			return "", fmt.Errorf("%w: a sessão já terminou", jobs.ErrRefused)
		case "sem ninguém":
			return "", errors.New("ninguém logado na máquina")
		}
		return "aceita por quem está na máquina", nil
	}
	out := a.runScreens(context.Background(), []acceptedScreen{{id: 1, p: jobs.ScreenParams{Reason: "ok"}},
		{id: 2, p: jobs.ScreenParams{Reason: "vencida"}}, {id: 3, p: jobs.ScreenParams{Reason: "sem ninguém"}}})
	if len(out) != 3 || out[0].Result.Status != protocol.JobResultOK || out[1].Result.Status != protocol.JobResultRejected ||
		out[2].Result.Status != protocol.JobResultFailed || !strings.Contains(out[2].Result.Detail, "ninguém logado") {
		t.Fatalf("%+v", out)
	}
}

func TestClienteDaTela(t *testing.T) {
	var visto *http.Request
	var corpo []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		visto = r
		corpo, _ = io.ReadAll(r.Body)
		if strings.HasSuffix(r.URL.Path, "/sumiu") {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, `{"entradas":[{"k":"tecla","t":"enter"}]}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "pd_cred", "v-teste")
	rep, err := c.Screen(context.Background(), "abc", telaremota.Upload{State: protocol.ScreenStateActive, JPEG: []byte{0xff, 0xd8, 0xff},
		W: 1280, H: 720, ScreenW: 1920, ScreenH: 1080, Detail: "linha\nnova"})
	if err != nil || len(rep.Inputs) != 1 || rep.Inputs[0].Key != "enter" {
		t.Fatalf("%+v %v", rep, err)
	}
	if visto.URL.Path != protocol.ScreenPath+"abc" || visto.Header.Get("Authorization") != "Bearer pd_cred" || visto.Header.Get(protocol.ScreenHeaderFrame) != "1280x720" ||
		visto.Header.Get(protocol.ScreenHeaderSize) != "1920x1080" || visto.Header.Get("Content-Type") != "image/jpeg" || len(corpo) != 3 ||
		visto.Header.Get(protocol.ScreenHeaderDetail) != "linha nova" || visto.Header.Get("Content-Encoding") != "" {
		t.Fatalf("pedido: %v %v", visto.Header, corpo)
	}
	// Sem quadro: sem corpo e sem os tamanhos.
	if _, err := c.Screen(context.Background(), "abc", telaremota.Upload{State: protocol.ScreenStateActive}); err != nil || len(corpo) != 0 ||
		visto.Header.Get(protocol.ScreenHeaderFrame) != "" {
		t.Fatalf("sem quadro: %v %d", err, len(corpo))
	}
	if _, err := c.Screen(context.Background(), "sumiu", telaremota.Upload{State: protocol.ScreenStateActive}); !errors.Is(err, telaremota.ErrSessionGone) {
		t.Fatalf("404: %v", err)
	}
}

// A varredura da rede roda uma vez por ciclo, mesmo com dois pedidos, e o resultado vai para
// os dois.
func TestRunNeighbors(t *testing.T) {
	a := &Agent{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	a.defaults()
	n := 0
	a.NeighborsJob = func(context.Context) (string, error) { n++; return "253 endereço(s) sondado(s)", nil }
	out := a.runNeighbors(context.Background(), []int64{7, 8})
	if n != 1 || len(out) != 2 || out[1].ID != 8 || out[0].Result.Status != protocol.JobResultOK || !strings.Contains(out[1].Result.Detail, "253") {
		t.Fatalf("%d %+v", n, out)
	}
	a.NeighborsJob = func(context.Context) (string, error) { return "", errors.New("sem rede IPv4") }
	if out := a.runNeighbors(context.Background(), []int64{9}); out[0].Result.Status != protocol.JobResultFailed {
		t.Fatalf("falha: %+v", out)
	}
}
