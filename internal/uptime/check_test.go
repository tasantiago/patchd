package uptime

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// daqui confere como em produção, mas aceita o próprio computador, onde os servidores do teste moram.
func daqui(ca []byte) *Checker {
	c := NewChecker(ca)
	c.transport = &http.Transport{TLSClientConfig: tlsConfig(), DisableKeepAlives: true}
	c.dial = (&net.Dialer{}).DialContext
	c.timeout = 2 * time.Second
	return c
}

func confere(t *testing.T, c *Checker, v string) Result {
	t.Helper()
	// O Parse recusa o próprio computador: aqui o endereço é montado à mão.
	a := Address{Host: v}
	if strings.Contains(v, "://") {
		req, err := http.NewRequest("GET", v, nil)
		if err != nil {
			t.Fatal(err)
		}
		a = Address{URL: req.URL}
	}
	return c.Check(t.Context(), a)
}

func TestConferePagina(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/ok", func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("oi")) })
	mux.HandleFunc("/login", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	mux.HandleFunc("/sumiu", http.NotFound)
	mux.HandleFunc("/quebrado", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) })
	mux.HandleFunc("/leva-ao-quebrado", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/quebrado", http.StatusFound) })
	mux.HandleFunc("/login-unico", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://login.exemplo.invalid/entrar", http.StatusFound)
	})
	mux.HandleFunc("/roda", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/roda", http.StatusFound) })
	mux.HandleFunc("/preso", func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(20 * time.Second):
		}
	})
	mux.HandleFunc("/corta", func(w http.ResponseWriter, r *http.Request) {
		c, _, _ := w.(http.Hijacker).Hijack()
		_ = c.Close()
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	c := daqui(nil)
	for p, quer := range map[string]struct {
		up           bool
		reason, note string
	}{
		"/ok": {up: true}, "/login": {up: true}, "/login-unico": {up: true}, "/roda": {up: true},
		"/sumiu":            {up: true, note: "respondeu 404"},
		"/quebrado":         {reason: "erro 503"},
		"/leva-ao-quebrado": {reason: "erro 503"},
		"/corta":            {reason: "fechou a conexão sem responder"},
	} {
		r := confere(t, c, srv.URL+p)
		if r.Up != quer.up || !strings.Contains(r.Reason, quer.reason) || !strings.Contains(r.Note, quer.note) || r.Up && r.Reason != "" || quer.note == "" && r.Note != "" || !r.CertUntil.IsZero() || !r.Answered {
			t.Errorf("%s: %+v", p, r)
		}
	}
	c.timeout = 200 * time.Millisecond
	if r := confere(t, c, srv.URL+"/preso"); r.Up || !strings.Contains(r.Reason, "não respondeu em") || r.Took < c.timeout || r.Answered {
		t.Errorf("preso: %+v", r)
	}
	c.timeout = 10 * time.Second // o Windows insiste uns 2 s numa porta fechada antes de dizer que ela recusou
	if r := confere(t, c, strings.Replace(srv.URL, "http://", "https://", 1)+"/ok"); r.Up || !strings.Contains(r.Reason, "não fala HTTPS") || !r.Answered {
		t.Errorf("https num servidor http: %+v", r)
	}
	// Só a porta: aberta, e fechada.
	porta := strings.TrimPrefix(srv.URL, "http://")
	if r := confere(t, c, porta); !r.Up {
		t.Errorf("porta aberta: %+v", r)
	}
	srv.Close()
	for _, v := range []string{porta, "http://" + porta + "/ok"} {
		if r := confere(t, c, v); r.Up || !strings.Contains(r.Reason, "recusou a conexão") || !r.Answered {
			t.Errorf("%s fechada: %+v", v, r)
		}
	}
	if r := confere(t, c, "http://nao-existe.exemplo.invalid/"); r.Up || !strings.Contains(r.Reason, "DNS") || r.Answered {
		t.Errorf("nome que não existe: %+v", r)
	}
	// Em produção, o nome que aponta para o próprio servidor não é conferido.
	if r := confere(t, NewChecker(nil), "http://127.0.0.1:1/"); r.Up || !strings.Contains(r.Reason, "próprio servidor") {
		t.Errorf("próprio servidor: %+v", r)
	}
}

// certificado de exemplo, autoassinado (serve de CA dele mesmo).
func certificado(t *testing.T, nome string, de, ate time.Time) (tls.Certificate, []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "teste"}, NotBefore: de, NotAfter: ate, IsCA: true, BasicConstraintsValid: true,
		KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	if ip := net.ParseIP(nome); ip != nil {
		tpl.IPAddresses = []net.IP{ip}
	} else {
		tpl.DNSNames = []string{nome}
	}
	der, err := x509.CreateCertificate(rand.Reader, tpl, tpl, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestConfereCertificado(t *testing.T) {
	agora := time.Now()
	sobe := func(cfg *tls.Config) string {
		srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
		srv.TLS = cfg
		srv.Config.ErrorLog = nil
		srv.StartTLS()
		t.Cleanup(srv.Close)
		return srv.URL
	}
	bom, ca := certificado(t, "127.0.0.1", agora.Add(-time.Hour), agora.Add(20*24*time.Hour))
	u := sobe(&tls.Config{Certificates: []tls.Certificate{bom}})
	if r := confere(t, daqui(ca), u); !r.Up || r.Note != "" || r.CertUntil.Sub(agora) < 19*24*time.Hour {
		t.Errorf("certificado bom: %+v", r)
	}
	if r := confere(t, daqui(nil), u); !r.Up || !strings.Contains(r.Note, "não conhece a CA") {
		t.Errorf("CA desconhecida não é sistema fora do ar: %+v", r)
	}
	velho, _ := certificado(t, "127.0.0.1", agora.Add(-48*time.Hour), agora.Add(-24*time.Hour))
	if r := confere(t, daqui(nil), sobe(&tls.Config{Certificates: []tls.Certificate{velho}})); r.Up || !strings.Contains(r.Reason, "o certificado venceu em") || r.CertUntil.IsZero() {
		t.Errorf("vencido: %+v", r)
	}
	outro, _ := certificado(t, "outro.exemplo.local", agora.Add(-time.Hour), agora.Add(time.Hour))
	if r := confere(t, daqui(nil), sobe(&tls.Config{Certificates: []tls.Certificate{outro}})); r.Up || !strings.Contains(r.Reason, "de outro nome") {
		t.Errorf("outro nome: %+v", r)
	}
	// O sistema que só abre com o e-CPF respondeu: está no ar.
	for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		if r := confere(t, daqui(ca), sobe(&tls.Config{Certificates: []tls.Certificate{bom}, ClientAuth: tls.RequireAnyClientCert, MinVersion: v, MaxVersion: v})); !r.Up || !strings.Contains(r.Note, "certificado digital de quem entra") {
			t.Errorf("pede certificado (%x): %+v", v, r)
		}
	}
}

func TestConferePrazoDeQuemChama(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if r := daqui(nil).Check(ctx, Address{Host: "192.0.2.1:443"}); r.Up || r.Reason == "" {
		t.Errorf("%+v", r)
	}
}
