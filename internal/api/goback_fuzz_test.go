package api

import (
	"net/url"
	"path"
	"strings"
	"testing"
)

// Qualquer coisa no cookie: o destino aceito é sempre uma página do painel, neste servidor.
func FuzzDestinoDepoisDeEntrar(f *testing.F) {
	for _, s := range []string{"/painel/atendimento/42?aba=x&q=%2F", "//x/painel/", "/painel/..;/x", "/painel/%2e%2e/%2e%2e/x", "/painel/x%5c..%5c", "/painel/x?u=https://y", "/painel/x#@y", "/painel/%00", "/painel/a//b"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		to := backTarget(s)
		if to == "" {
			return
		}
		u, err := url.Parse(to)
		if err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(to, "/painel/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\r\n\\ ") || !strings.HasPrefix(path.Clean(u.Path), "/painel/") {
			t.Errorf("%q aceito como %q (%v)", s, to, err)
		}
		if again := backTarget(to); again != to {
			t.Errorf("%q não é estável: %q", to, again)
		}
	})
}

// O endereço do ITSM, com qualquer nome de computador e de pessoa: continua no mesmo servidor.
func FuzzEnderecoDoITSM(f *testing.F) {
	f.Add("https://chamados.exemplo.local/novo?eq={computador}&u={usuario}", "SALA-1", "ana&admin=1")
	f.Add("http://192.0.2.1:8080/{patrimonio}", "../..", "#x")
	f.Add("https://x{usuario}", "a", "b")
	f.Fuzz(func(t *testing.T, v, pc, quem string) {
		ok, err := ParseITSMURL(v)
		if err != nil || ok == "" {
			return
		}
		base, err := url.Parse(itsmFill(ok, "x", "x", "x"))
		if err != nil {
			t.Fatalf("%q: %v", ok, err)
		}
		u, err := url.Parse(itsmFill(ok, pc, pc, quem))
		if err != nil || u.Host != base.Host || u.Scheme != base.Scheme || u.User != nil || len(u.Query()) > len(base.Query()) {
			t.Errorf("%q com %q e %q: %v %v", ok, pc, quem, u, err)
		}
	})
}
