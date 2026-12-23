package sysproxy

import (
	"context"
	"errors"
	"net/url"
	"testing"
	"time"
)

func endereco(t *testing.T, v string) *url.URL {
	t.Helper()
	u, err := url.Parse(v)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

func texto(u *url.URL) string {
	if u == nil {
		return ""
	}
	return u.String()
}

func TestEscolheOProxyDaLista(t *testing.T) {
	for _, c := range []struct{ lista, https, http string }{
		{"", "", ""},
		{"proxy.exemplo.local:8080", "http://proxy.exemplo.local:8080", "http://proxy.exemplo.local:8080"},
		{"http=a.exemplo.local:80;https=b.exemplo.local:81", "http://b.exemplo.local:81", "http://a.exemplo.local:80"},
		{"a.exemplo.local:80; b.exemplo.local:81", "http://a.exemplo.local:80", "http://a.exemplo.local:80"},
		{"http://ana:segredo@a.exemplo.local:80/x", "http://a.exemplo.local:80", "http://a.exemplo.local:80"},
		{"socks=s.exemplo.local:1080", "socks5://s.exemplo.local:1080", "socks5://s.exemplo.local:1080"},
		{"a.exemplo.local", "http://a.exemplo.local:80", "http://a.exemplo.local:80"},
		{"ftp=x:21", "", ""}, {"%%%", "", ""},
	} {
		if g := texto(pick(c.lista, "https")); g != c.https {
			t.Errorf("%q https: %q, quero %q", c.lista, g, c.https)
		}
		if g := texto(pick(c.lista, "http")); g != c.http {
			t.Errorf("%q http: %q, quero %q", c.lista, g, c.http)
		}
	}
}

func TestExcecoesDoProxy(t *testing.T) {
	const lista = "*.exemplo.local;192.0.2.*;<local>;https://so-este.exemplo.org:443"
	for host, fora := range map[string]bool{"processo.exemplo.local": true, "EXEMPLO.LOCAL": false, "a.b.exemplo.local.": true, "192.0.2.40": true, "198.51.100.1": false,
		"intranet": true, "www.exemplo.org": false, "so-este.exemplo.org": true, "localhost": true, "127.0.0.1": true, "::1": true, "2001:db8::1": false} {
		if g := bypassed(lista, host); g != fora {
			t.Errorf("%s: %v", host, g)
		}
	}
	if bypassed("", "intranet") {
		t.Error("sem <local>, o nome curto vai pelo proxy")
	}
	if !match("*a*b*", "xxaxxbxx") || match("*a*b", "ab c") || !match("*", "") {
		t.Error("curingas")
	}
}

func TestProxyDoMac(t *testing.T) {
	const texto1 = "<dictionary> {\n  ExceptionsList : <array> {\n    0 : *.local\n    1 : 169.254/16\n  }\n  ExcludeSimpleHostnames : 1\n  HTTPEnable : 0\n  HTTPSEnable : 1\n  HTTPSPort : 8080\n  HTTPSProxy : proxy.exemplo.org\n}\n"
	for v, quer := range map[string]string{"https://www.exemplo.org/": "http://proxy.exemplo.org:8080", "http://www.exemplo.org/": "", "https://processo.exemplo.local/": "", "https://intranet/": ""} {
		if g, err := scutil(texto1, endereco(t, v)); err != nil || texto(g) != quer {
			t.Errorf("%s: %q %v", v, texto(g), err)
		}
	}
	const script = "<dictionary> {\n  ProxyAutoConfigEnable : 1\n  ProxyAutoConfigURLString : http://proxy.exemplo.org/proxy.pac\n}\n"
	if _, err := scutil(script, endereco(t, "https://www.exemplo.org/")); !errors.Is(err, ErrScript) {
		t.Errorf("script: %v", err)
	}
	if g, err := scutil("", endereco(t, "https://www.exemplo.org/")); g != nil || err != nil {
		t.Errorf("vazio: %v %v", g, err)
	}
}

// Lê a configuração de verdade deste computador: não pode travar nem falhar, qualquer que seja.
func TestLeOProxyDeVerdade(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	p, err := For(ctx, endereco(t, "https://www.exemplo.org/"))
	if err != nil && !errors.Is(err, ErrScript) {
		t.Fatal(err)
	}
	if p != nil && (p.User != nil || p.Hostname() == "") {
		t.Errorf("proxy: %v", p)
	}
	if p, err := For(ctx, endereco(t, "https://127.0.0.1/")); err != nil && !errors.Is(err, ErrScript) || err == nil && p != nil {
		t.Errorf("o próprio computador: %v %v", p, err)
	}
}
