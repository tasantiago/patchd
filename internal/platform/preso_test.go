//go:build !windows

package platform

import (
	"context"
	"strings"
	"testing"
	"time"
)

// Um comando que deixa um processo em segundo plano com a saída aberta não prende o agente.
func TestComandoQueDeixaFilhoNaoPrende(t *testing.T) {
	start := time.Now()
	out, err := ExecRunner{Timeout: time.Second}.Run(context.Background(), "/bin/sh", "-c", "echo pronto; sleep 12 &")
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("preso por %s, com prazo de 1s", d)
	}
	if err != nil || strings.TrimSpace(string(out)) != "pronto" {
		t.Errorf("o comando terminou bem: %q %v", out, err)
	}
	start = time.Now()
	if _, err = (ExecRunner{Timeout: time.Second}).Run(context.Background(), "/bin/sh", "-c", "sleep 12 & sleep 12"); err == nil || !strings.Contains(err.Error(), "prazo") {
		t.Errorf("prazo: %v", err)
	}
	if d := time.Since(start); d > 8*time.Second {
		t.Errorf("preso por %s depois do prazo", d)
	}
}
