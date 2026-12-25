//go:build !windows

package platform

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestAbrirSoArquivoComum(t *testing.T) {
	dir, fora := t.TempDir(), t.TempDir()
	at := func(n string) string { return filepath.Join(dir, n) }
	_ = os.WriteFile(at("comum"), []byte("x"), 0o600)
	_ = os.WriteFile(filepath.Join(fora, "segredo"), []byte("x"), 0o600)
	_ = os.Mkdir(at("pasta"), 0o700)
	_ = os.Symlink("comum", at("atalho"))
	_ = os.Symlink(filepath.Join(fora, "segredo"), at("atalho-para-fora"))
	if err := syscall.Mkfifo(at("cano"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for nome, c := range map[string]struct{ solto, dentro, pasta bool }{
		"comum": {true, true, false}, "atalho": {false, true, false}, "atalho-para-fora": {}, "pasta": {false, false, true}, "cano": {}, "nada": {},
	} {
		for modo, x := range map[string]struct {
			quer bool
			abre func() (*os.File, error)
		}{
			"solto":  {c.solto, func() (*os.File, error) { return OpenPlain(at(nome)) }},
			"dentro": {c.dentro, func() (*os.File, error) { return OpenPlainIn(root, nome) }},
			"pasta":  {c.pasta, func() (*os.File, error) { return OpenDirIn(root, nome) }},
		} {
			fim := make(chan error, 1)
			go func() {
				f, err := x.abre()
				if err == nil {
					_ = f.Close()
				}
				fim <- err
			}()
			select {
			case err := <-fim:
				if (err == nil) != x.quer {
					t.Errorf("%s, %s: %v", nome, modo, err)
				}
			case <-time.After(3 * time.Second):
				t.Fatalf("%s, %s: ficou preso", nome, modo)
			}
		}
	}
	// Trocado entre a conferência e a abertura.
	antes, _ := os.Lstat(at("comum"))
	_ = os.WriteFile(at("outro"), []byte("y"), 0o600)
	f, _ := os.Open(at("outro"))
	if _, err := same(f, antes, "outro"); !errors.Is(err, ErrNotPlain) {
		t.Errorf("outro arquivo no lugar: %v", err)
	}
}
