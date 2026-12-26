//go:build !windows

package bait

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// Quem troca a pasta das iscas por um cano não pode parar a vigia: ela é a mesma para todos os usuários do computador.
func TestCanoNoLugarDaPastaDasIscas(t *testing.T) {
	home := t.TempDir()
	if err := syscall.Mkfifo(filepath.Join(home, Folder), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(home)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	fim := make(chan error, 1)
	go func() { _, err := list(root); fim <- err }()
	select {
	case err := <-fim:
		if err == nil {
			t.Error("leu um cano como pasta")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a vigia ficou presa")
	}
}
