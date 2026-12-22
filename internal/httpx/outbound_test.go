package httpx

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestOutboundRecusaOProprioServidor(t *testing.T) {
	batidas := 0
	alvo := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { batidas++ }))
	defer alvo.Close()
	porta := alvo.URL[strings.LastIndex(alvo.URL, ":"):]
	o := Outbound().(*outbound)
	o.t.Proxy = nil
	hc := &http.Client{Transport: o, Timeout: 5 * time.Second}
	for _, u := range []string{
		alvo.URL, "http://localhost" + porta, "http://[::ffff:127.0.0.1]" + porta, "http://0.0.0.0" + porta,
		"http://127.1.2.3" + porta, "http://169.254.169.254/latest/meta-data/",
	} {
		r, err := hc.Get(u)
		if err == nil {
			r.Body.Close()
		}
		if !errors.Is(err, ErrInternalAddress) {
			t.Errorf("%s: %v", u, err)
		}
	}
	if batidas != 0 {
		t.Errorf("%d pedidos chegaram", batidas)
	}
	// Sem depender de a máquina do teste ter IPv6.
	direto := context.WithValue(t.Context(), directKey{}, true)
	for _, a := range []string{"[::1]:443", "[fe80::1%eth0]:443", "[ff02::1]:443", "[::]:443", "[::ffff:169.254.169.254]:80", "nada"} {
		if err := refuseInternal(direto, "tcp", a, nil); !errors.Is(err, ErrInternalAddress) {
			t.Errorf("%s aceito: %v", a, err)
		}
	}
	for _, a := range []string{"[2001:db8::1]:443", "10.1.2.3:443", "192.168.0.5:443"} {
		if err := refuseInternal(direto, "tcp", a, nil); err != nil {
			t.Errorf("%s: %v", a, err)
		}
	}
	// A rede interna da instituição continua valendo: a recusa seria outra (sem rota, prazo).
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://192.0.2.10/instalador.exe", nil)
	if r, err := hc.Do(req); err == nil {
		r.Body.Close()
	} else if errors.Is(err, ErrInternalAddress) {
		t.Errorf("rede interna recusada: %v", err)
	}
}

// Com o proxy do ambiente (que pode estar no próprio servidor), a conexão é com ele.
func TestOutboundPeloProxyLocal(t *testing.T) {
	pedido := ""
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { pedido = r.URL.String() }))
	defer proxy.Close()
	o := Outbound().(*outbound)
	u, _ := url.Parse(proxy.URL)
	o.t.Proxy = http.ProxyURL(u)
	r, err := (&http.Client{Transport: o}).Get("http://espelho.exemplo.local/a.exe")
	if err != nil {
		t.Fatal(err)
	}
	r.Body.Close()
	if pedido != "http://espelho.exemplo.local/a.exe" {
		t.Errorf("o proxy recebeu %q", pedido)
	}
}
