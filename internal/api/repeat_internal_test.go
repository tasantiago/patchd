package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// A página mostrada na hora (o token que aparece uma vez) e o erro rodam de novo; o pânico no primeiro não
// prende os outros; nada fica guardado depois da janela.
func TestRepeticaoDoFormulario(t *testing.T) {
	const janela = 250 * time.Millisecond // com 50 ms, uma máquina lenta do CI perdia a repetição
	defer SetRepeatWindow(janela)()
	var p repeats
	pedido := func(corpo string) *http.Request {
		r := httptest.NewRequest("POST", "/painel/x", strings.NewReader(corpo))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}
	roda := func(corpo string, h func(http.ResponseWriter)) *httptest.ResponseRecorder {
		r, w := pedido(corpo), httptest.NewRecorder()
		k, ok := repeatKey(r, []byte("s"))
		if !ok {
			t.Fatal("sem chave")
		}
		func() {
			defer func() { _ = recover() }()
			p.do(w, r, k, h)
		}()
		return w
	}
	var n atomic.Int32
	vai := func(w http.ResponseWriter) {
		n.Add(1)
		w.Header().Set("Location", "/ok")
		w.WriteHeader(http.StatusSeeOther)
	}
	for _, c := range []struct {
		h    func(http.ResponseWriter)
		vale int32
	}{
		{vai, 1},
		{func(w http.ResponseWriter) { n.Add(1); _, _ = w.Write([]byte("token")) }, 2},
		{func(w http.ResponseWriter) { n.Add(1); w.WriteHeader(500) }, 2},
		{func(http.ResponseWriter) { n.Add(1); panic("x") }, 2},
	} {
		n.Store(0)
		roda("a=1", c.h)
		roda("a=1", c.h)
		if n.Load() != c.vale {
			t.Errorf("rodou %d, quero %d", n.Load(), c.vale)
		}
		time.Sleep(janela + 10*time.Millisecond)
	}
	if w := roda("a=1", vai); w.Code != http.StatusSeeOther {
		t.Error(w.Code)
	}
	if w := roda("a=1", vai); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/ok" {
		t.Errorf("a repetida: %d %s", w.Code, w.Header().Get("Location"))
	}
	guardados := func() int {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.m)
	}
	for fim := time.Now().Add(20 * time.Second); guardados() != 0; time.Sleep(20 * time.Millisecond) {
		if time.Now().After(fim) {
			t.Fatalf("sobraram %d", guardados())
		}
	}
	// Fora: o envio de arquivo e os comandos da Tela remota.
	arq := httptest.NewRequest("POST", "/painel/x", strings.NewReader("x"))
	arq.Header.Set("Content-Type", "multipart/form-data; boundary=b")
	for _, r := range []*http.Request{arq, httptest.NewRequest("POST", "/painel/tela/s1/tecla", nil), httptest.NewRequest("GET", "/painel/x", nil)} {
		if _, ok := repeatKey(r, []byte("s")); ok {
			t.Errorf("%s %s não entra", r.Method, r.URL)
		}
	}
	a, _ := repeatKey(pedido("a=1"), []byte("s"))
	b, _ := repeatKey(pedido("a=1"), []byte("outra"))
	if a == b {
		t.Error("sessões diferentes, chaves diferentes")
	}
}
