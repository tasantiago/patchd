package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/tasantiago/patchd/internal/protocol"
)

// O servidor (ou um proxy reverso na frente dele) que redireciona de https para http não
// recebe a credencial da máquina em texto claro: o Go a repassaria no redirecionamento para o
// mesmo host. O agente recusa; de http para https, segue.
func TestRedirecionamentoParaHTTPNaoLevaACredencial(t *testing.T) {
	vazou := make(chan string, 4)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		vazou <- r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{}`))
	}))
	defer plain.Close()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, plain.URL+r.URL.Path, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "cred-da-maquina", "teste")
	c.HTTP.Transport = srv.Client().Transport
	_, err := c.SelfServiceCatalog(context.Background(), protocol.SelfServiceUser{Account: `EXEMPLO\ana`, Groups: []string{}})
	if err == nil || !strings.Contains(err.Error(), "https para http") {
		t.Errorf("redirecionamento para http aceito: %v", err)
	}
	select {
	case h := <-vazou:
		t.Fatalf("o http recebeu a requisição (Authorization %q)", h)
	default:
	}

	// De http para https (o servidor que só aceita https): segue.
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, srv.URL+"/ok", http.StatusTemporaryRedirect)
	}))
	defer up.Close()
	if err := NoDowngrade(httptest.NewRequest("GET", srv.URL+"/ok", nil), []*http.Request{httptest.NewRequest("GET", up.URL, nil)}); err != nil {
		t.Errorf("http → https recusado: %v", err)
	}
	via := make([]*http.Request, 10)
	for i := range via {
		via[i] = httptest.NewRequest("GET", srv.URL, nil)
	}
	if NoDowngrade(httptest.NewRequest("GET", srv.URL, nil), via) == nil {
		t.Error("mais de 10 redirecionamentos")
	}
}
