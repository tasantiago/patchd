package main

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// A assinatura que preenche a "organização aceita" só se lê por https: link http é recusado
// sem pedir nada, e um redirecionamento para http também.
func TestAssinaturaSoPorHTTPS(t *testing.T) {
	org, subj, note := signerOf(context.Background(), "http://exemplo.local/instalador.exe", "patchd-teste")
	if org != "" || subj != "" || !strings.Contains(note, "não é https") {
		t.Errorf("link http: %q %q %q", org, subj, note)
	}
	para := func(s string) *http.Request { u, _ := url.Parse(s); return &http.Request{URL: u} }
	if err := sigHTTP.CheckRedirect(para("http://espelho.exemplo.local/instalador.exe"), nil); err == nil {
		t.Error("redirecionamento para http aceito na leitura da assinatura")
	}
	if err := sigHTTP.CheckRedirect(para("https://espelho.exemplo.local/instalador.exe"), nil); err != nil {
		t.Errorf("redirecionamento para https: %v", err)
	}
}
