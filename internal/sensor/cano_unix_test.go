//go:build !windows

package sensor

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// A pergunta "existe este arquivo?" aponta para uma pasta que pode ser da pessoa. Um cano no lugar do arquivo prenderia o agente.
func TestPerguntaDeArquivoSobreUmCano(t *testing.T) {
	dir := t.TempDir()
	cano, atalho := filepath.Join(dir, "cano"), filepath.Join(dir, "atalho")
	if err := syscall.Mkfifo(cano, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = os.Symlink(cano, atalho)
	for _, p := range []string{cano, atalho, "/dev/null"} {
		fim := make(chan string, 1)
		go func() { fim <- (Sensors{}).file(p).Value }()
		select {
		case v := <-fim:
			if v != "não é um arquivo comum" {
				t.Errorf("%s: %q", p, v)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: ficou preso", p)
		}
	}
}
