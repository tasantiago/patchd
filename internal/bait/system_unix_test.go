//go:build !windows

package bait

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

var ataquesDoSistema = map[string]func(pasta string){
	"vira um canal (FIFO)": func(p string) {
		_ = os.Remove(filepath.Join(p, "fotos.jpg"))
		_ = syscall.Mkfifo(filepath.Join(p, "fotos.jpg"), 0o644)
	},
}

// A pasta é do usuário: um atalho plantado no lugar da isca não leva o agente (root) para fora dela.
func TestIscaNaoSegueAtalho(t *testing.T) {
	casa, fora := t.TempDir(), t.TempDir()
	if err := os.Symlink(fora, filepath.Join(casa, Folder)); err != nil {
		t.Fatal(err)
	}
	b := nova(t, t.TempDir(), casa)
	b.SetPolicy(ligada)
	b.passa(t, 0)
	if l, _ := os.ReadDir(fora); len(l) != 0 {
		t.Fatalf("escreveu fora da pasta do usuário: %v", l)
	}
	// E um atalho para um arquivo do sistema, no lugar de uma isca, não é lido nem apagado.
	_ = os.Remove(filepath.Join(casa, Folder))
	b.passa(t, placeEvery)
	alvo := filepath.Join(fora, "segredo")
	escreve(t, alvo, "x")
	isca := filepath.Join(casa, Folder, "fotos.jpg")
	_ = os.Remove(isca)
	if err := os.Symlink(alvo, isca); err != nil {
		t.Fatal(err)
	}
	b.passa(t, 10*time.Second)
	b.SetPolicy(nil)
	if !existe(alvo) || !existe(isca) {
		t.Error("apagou pelo atalho")
	}
}

func TestDonoDasIscas(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("precisa de root")
	}
	casa := t.TempDir()
	if err := os.Chown(casa, 65534, 65534); err != nil {
		t.Fatal(err)
	}
	uid, gid, ok := OwnerOf(casa)
	b := nova(t, t.TempDir())
	b.homes = []Home{{casa, uid, gid}}
	b.SetPolicy(ligada)
	b.passa(t, 0)
	for _, p := range []string{Folder, filepath.Join(Folder, "fotos.jpg")} {
		if u, _, _ := OwnerOf(filepath.Join(casa, Folder)); !ok || u != 65534 {
			t.Errorf("%s é do uid %d: o programa malicioso, com a conta da pessoa, não conseguiria mexer", p, u)
		}
	}
}
