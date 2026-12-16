package main

import (
	"context"
	"strings"
	"testing"
)

type gravadorMac struct{ linhas []string }

func (r *gravadorMac) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.linhas = append(r.linhas, name+" "+strings.Join(args, " | "))
	return nil, nil
}

func TestDesligarNoMac(t *testing.T) {
	r := &gravadorMac{}
	if err := macShutdown(r)(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if len(r.linhas) != 1 || r.linhas[0] != "/sbin/shutdown -h | +2 | patchd (job 7): desligando a máquina que o patchd ligou pela rede para atualizar." {
		t.Errorf("%v", r.linhas)
	}
}
