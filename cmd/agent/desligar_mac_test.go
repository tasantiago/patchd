package main

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

func TestDesligarNoMac(t *testing.T) {
	var linhas []string
	start := func(_ context.Context, name string, args ...string) error {
		linhas = append(linhas, name+" "+strings.Join(args, " | "))
		return nil
	}
	if err := macShutdown(start)(context.Background(), 7); err != nil {
		t.Fatal(err)
	}
	if len(linhas) != 1 || linhas[0] != "/sbin/shutdown -h | +2 | patchd (job 7): desligando a máquina que o patchd ligou pela rede para atualizar." {
		t.Errorf("%v", linhas)
	}
}

// O filho que fica rodando com a saída herdada (como o do shutdown do macOS) não segura o
// agente: só o processo iniciado é esperado.
func TestComandoQueSeDesdobraNaoSeguraOAgente(t *testing.T) {
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("sem /bin/sh")
	}
	inicio := time.Now()
	if err := startDetached(context.Background(), "/bin/sh", "-c", "sleep 5 & echo agendado"); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(inicio); d > 3*time.Second {
		t.Fatalf("esperou o filho: %s", d)
	}
	if err := startDetached(context.Background(), "/bin/sh", "-c", "exit 3"); err == nil {
		t.Error("o erro do comando sumiu")
	}
}
